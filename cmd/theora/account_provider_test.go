package main_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func accountVertexCredential(t *testing.T) any {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"provider": "vertex", "service_account": map[string]string{
		"type": "service_account", "project_id": "library", "client_email": "reader@library.invalid",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	}}
}

const accountBook = "The Silver Orchard"
const accountTitle = "The title is " + accountBook + "."

func checkAccountBook(t *testing.T, output string) {
	t.Helper()
	if !strings.Contains(output, accountBook) {
		t.Errorf("provider did not receive the book title: %s", output)
	}
}

const accountNote = "Plant basil in May."

const accountThought = "**Finding the title**\n\nThe file names it."

// Exercise effort measurement, tool replies and attachments once per request format.
// Provider-specific authentication and fallback are covered by TestDirectProviderFallbackAndTools.
func TestSRTAccountProviderToolReply(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ provider, endpoint string }{
		{"tokenharbor", "tokenharbor.ai/v1/responses"},
		{"anthropic", "api.anthropic.com/v1/messages"},
		{"gemini", "generativelanguage.googleapis.com/v1beta/models/chat:streamGenerateContent"},
		{"hive", "api-cdn.thehive.ai/api/v3/chat/completions"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			t.Parallel()
			testdir.SRT(t)
			home, profile := testdir.Home(t)
			writeSettings(t, home, allRoles(modelTarget(tc.provider, "chat")))
			repo := projectRepo(t)
			testdir.Write(t, filepath.Join(repo, "title.txt"), accountBook)
			next := testdir.Sequence(false, true)
			var probes atomic.Int32
			var attached atomic.Pointer[[]byte] // the request that carried the attached files
			model := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					io.WriteString(w, `{"data":[{"id":"chat","context_window":100000}]}`)
					return
				}
				if tc.provider == "tokenharbor" && r.Header.Get("x-th-confirm-spend") != "true" {
					t.Error("Token Harbor request missing spend confirmation")
				}
				if r.Host+r.URL.Path != tc.endpoint {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if accountProbe(t, w, r, tc.provider) {
					probes.Add(1)
					return
				}
				final, ok := next()
				if !ok {
					raw, err := io.ReadAll(r.Body)
					if err != nil || !bytes.Contains(raw, []byte(accountNote)) || !attached.CompareAndSwap(nil, &raw) {
						http.Error(w, "unexpected additional fixture request", http.StatusBadRequest)
						return
					}
					r.Body, final = io.NopCloser(bytes.NewReader(raw)), true
				}
				switch tc.provider {
				case "anthropic":
					accountLongTail(t, r)
					accountMessages(t, w, r, final)
				case "hive":
					accountCompletions(t, w, r, final)
				case "gemini":
					accountGemini(t, w, r, final)
				default:
					accountResponses(t, w, r, final)
				}
			})
			c := startConsole(t, home, profile, model)
			c.call("POST", "/api/accounts", map[string]string{"provider": tc.provider, "key": "fixture-key"}, 200)
			events := c.events(t.Context(), "")
			path := c.createWithModel(repo, "Read title.txt and tell me the title.", "", modelTarget(tc.provider, "chat"))
			c.waitReply(events, path, accountTitle)
			if got, want := c.thoughts(path), []string{accountThought, accountThought}; !slices.Equal(got, want) {
				t.Errorf("thinking before the call and the answer: %q", got)
			}
			// The fixture catalog reports no efforts: five candidate levels and one request without effort.
			if n := probes.Load(); n != 6 {
				t.Errorf("effort measurement sent %d requests", n)
			}
			// A person who hides the thinking gets none, and Claude is not asked for it.
			c.call("PUT", "/api/settings/console", map[string]string{"think": "hide"}, 200)
			accountFiles(t, c, events, path, tc.provider, &attached)
			if got := c.thoughts(path); len(got) != 2 {
				t.Errorf("thinking kept while hidden: %q", got)
			}
		})
	}
}

// accountFiles sends a text file and a PDF as the next words and checks the request the provider received.
func accountFiles(t *testing.T, c *testConsole, events consoleEvents, path, provider string, attached *atomic.Pointer[[]byte]) {
	t.Helper()
	const ask = "What do these say?"
	plan := codex.File{Name: "plan.pdf", Data: []byte("%PDF-1.4\n%%EOF\n")}
	files := []codex.File{{Name: "notes.txt", Data: []byte(accountNote)}, plan}
	pdf := base64.StdEncoding.EncodeToString(plan.Data)
	// The Responses providers share one form.
	sent := []string{`"type":"input_file"`, `"filename":"plan.pdf"`, `"file_data":"data:application/pdf;base64,` + pdf + `"`}
	switch provider {
	case "anthropic":
		sent = []string{`"display":"omitted"`, `"type":"document"`, `"media_type":"application/pdf"`, `"data":"` + pdf + `"`}
	case "hive":
		sent = []string{`"type":"file"`, `"filename":"plan.pdf"`, `"file_data":"data:application/pdf;base64,` + pdf + `"`}
	case "gemini":
		sent = []string{`"mimeType":"application/pdf"`, `"data":"` + pdf + `"`}
	}
	c.call("POST", path+"/messages", map[string]any{"text": ask, "files": c.attach(path, files...)}, 200)
	waitConsole(t, events, "reply to the attached files", func() bool {
		v := c.view(path)
		asked := slices.IndexFunc(v.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == ask })
		return v.Status == "idle" && asked >= 0 && slices.ContainsFunc(v.Items[asked+1:], func(i conversation.Item) bool { return i.Kind == "assistant" })
	})
	raw := attached.Load()
	if raw == nil {
		t.Fatal("no request carried the attached files")
	}
	for _, part := range append(sent, `notes.txt\n`+accountNote) {
		if !bytes.Contains(*raw, []byte(part)) {
			t.Errorf("request with the attached files lacks %s", part)
		}
	}
}

// accountLongTail checks that a conversation request keeps its end cached for an hour,
// since the next request waits on a person.
func accountLongTail(t *testing.T, r *http.Request) {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var req struct {
		Messages []struct {
			Content []struct {
				Cache struct{ TTL string } `json:"cache_control"`
			}
		}
	}
	if err := json.Unmarshal(raw, &req); err != nil || len(req.Messages) == 0 {
		t.Fatalf("read Messages request: %v", err)
	}
	blocks := req.Messages[len(req.Messages)-1].Content
	if ttl := blocks[len(blocks)-1].Cache.TTL; ttl != "1h" {
		t.Errorf("conversation request end cached for %q, want 1h", ttl)
	}
}

// accountProbe answers an effort measurement request with a short text in the provider's format.
func accountProbe(t *testing.T, w http.ResponseWriter, r *http.Request, provider string) bool {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Error(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if !bytes.Contains(raw, []byte(codex.ProbeInstructions)) {
		return false
	}
	switch provider {
	case "anthropic":
		fmt.Fprint(w, "event: content_block_start\ndata: {\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"OK\"}}\n\n"+
			"event: content_block_stop\ndata: {\"index\":0}\n\nevent: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n")
	case "hive":
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	case "gemini":
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"OK\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	default:
		testdir.WriteModelResponse(t, w, testdir.Text("OK"))
	}
	return true
}

func accountResponses(t *testing.T, w http.ResponseWriter, r *http.Request, final bool) {
	if final {
		req, err := testdir.ReadModelRequest(r)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		checkAccountBook(t, testdir.ToolOutput(req, "lookup"))
		testdir.WriteModelResponse(t, w, testdir.Reply(testdir.Thought(accountThought), testdir.Text(accountTitle).Items[0]))
		return
	}
	call := testdir.Call("read", "path", "title.txt")
	call.CallID = "lookup"
	testdir.WriteModelResponse(t, w, testdir.Reply(testdir.Thought(accountThought), call))
}

func accountMessages(t *testing.T, w http.ResponseWriter, r *http.Request, final bool) {
	event := func(name, data string) { fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data) }
	event("content_block_start", `{"index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`)
	event("content_block_delta", fmt.Sprintf(`{"index":0,"delta":{"type":"thinking_delta","thinking":%q}}`, accountThought))
	event("content_block_delta", `{"index":0,"delta":{"type":"signature_delta","signature":"c2VhbGVk"}}`)
	event("content_block_stop", `{"index":0}`)
	if final {
		var req struct {
			Messages []struct {
				Role    string
				Content []struct {
					Type    string
					ID      string "json:\"tool_use_id\""
					Content string
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		var output string
		for _, message := range req.Messages {
			for _, block := range message.Content {
				if message.Role == "user" && block.Type == "tool_result" && block.ID == "lookup" {
					output = block.Content
				}
			}
		}
		checkAccountBook(t, output)
		event("content_block_start", fmt.Sprintf("{\"index\":1,\"content_block\":{\"type\":\"text\",\"text\":%q}}", accountTitle))
		event("content_block_stop", "{\"index\":1}")
		event("message_delta", "{\"delta\":{\"stop_reason\":\"end_turn\"}}")
		event("message_stop", "{}")
		return
	}
	event("content_block_start", `{"index":1,"content_block":{"type":"tool_use","id":"lookup","name":"read","input":{}}}`)
	event("content_block_delta", `{"index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"title.txt\"}"}}`)
	event("content_block_stop", `{"index":1}`)
	event("message_delta", `{"delta":{"stop_reason":"tool_use"}}`)
	event("message_stop", "{}")
}

func accountCompletions(t *testing.T, w http.ResponseWriter, r *http.Request, final bool) {
	delta := "{\"tool_calls\":[{\"index\":0,\"id\":\"lookup\",\"type\":\"function\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"title.txt\\\"}\"}}]}"
	reason := "tool_calls"
	if final {
		var req struct {
			Messages []struct {
				Role    string
				ID      string "json:\"tool_call_id\""
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		var output string
		for _, message := range req.Messages {
			if message.Role == "tool" && message.ID == "lookup" {
				if err := json.Unmarshal(message.Content, &output); err != nil {
					t.Error(err)
				}
			}
		}
		checkAccountBook(t, output)
		delta = fmt.Sprintf("{\"content\":%q}", accountTitle)
		reason = "stop"
	}
	fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":%q}}]}\n\n", accountThought)
	fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", delta, reason)
}

func accountGemini(t *testing.T, w http.ResponseWriter, r *http.Request, final bool) {
	part := "{\"functionCall\":{\"name\":\"read\",\"args\":{\"path\":\"title.txt\"}}}"
	if final {
		var req struct {
			Contents []struct {
				Role  string
				Parts []struct {
					FunctionResponse struct {
						Name     string
						Response struct{ Output string }
					}
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		var output string
		for _, content := range req.Contents {
			for _, p := range content.Parts {
				if content.Role == "user" && p.FunctionResponse.Name == "read" {
					output = p.FunctionResponse.Response.Output
				}
			}
		}
		checkAccountBook(t, output)
		part = fmt.Sprintf("{\"text\":%q}", accountTitle)
	}
	fmt.Fprintf(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":%q,\"thought\":true}]}}]}\n\n", accountThought)
	fmt.Fprintf(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[%s]},\"finishReason\":\"STOP\"}]}\n\n", part)
}
