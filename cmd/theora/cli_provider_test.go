package main_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// cliProvider is one model provider as its HTTP wire format shows it.
type cliProvider struct {
	id, model, host, path string
	header, value         string // the credential header
	auth                  string // the account file
	history               string // the request field that holds the conversation
	reply                 []string
	check                 func(t *testing.T, r *http.Request, first, second map[string]json.RawMessage)
}

type cliRequest struct {
	r    *http.Request
	body []byte
	at   time.Time
}

type cliDelta struct {
	Text    string
	Restart bool
}

var cliResponses = []string{`{"type":"response.output_text.delta","delta":"one"}`, `{"type":"response.output_text.delta","delta":" two"}`,
	`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"one two"}]}}`,
	`{"type":"response.completed","response":{"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40},"output_tokens":5}}}`}

// cliCacheKey checks that both turns carry the same cache key and these cache options.
func cliCacheKey(t *testing.T, first, second map[string]json.RawMessage, options string) string {
	t.Helper()
	var key string
	if json.Unmarshal(second["prompt_cache_key"], &key) != nil || key == "" || !bytes.Equal(first["prompt_cache_key"], second["prompt_cache_key"]) || string(second["prompt_cache_options"]) != options {
		t.Errorf("cache key %s, %s, options %s", first["prompt_cache_key"], second["prompt_cache_key"], second["prompt_cache_options"])
	}
	return key
}

func cliEffort(t *testing.T, body map[string]json.RawMessage, field, want string) {
	t.Helper()
	var v struct{ Effort string }
	if json.Unmarshal(body[field], &v) != nil || v.Effort != want {
		t.Errorf("%s = %s, want effort %s", field, body[field], want)
	}
}

// D5, D42: a console conversation with each provider. The assistant's text arrives as deltas
// whatever the stream format; a stream the provider fails, a connection that breaks mid-stream and
// an account that cannot serve the model each start the text over; the second turn of a
// conversation goes to the same host and account with the same cache key and the first turn as
// its prefix, and the usage report counts each format's tokens and cache hits.
func TestCLIProviderWire(t *testing.T) {
	t.Parallel()
	rows := cliProviderRows(t)
	c := newTaskCLI(t)
	repo := filepath.Join(filepath.Dir(c.path), "repo")
	secrets := filepath.Join(c.profile, ".theora", "secrets")
	var targets []string
	for _, p := range rows {
		writeFile(t, filepath.Join(secrets, p.id+"-auth.json"), p.auth)
		targets = append(targets, fmt.Sprintf(`{"provider":%q,"model":%q,"effort":"high","context_window":100000}`, p.id, p.model))
	}
	// A second tokenharbor account serves the model the first cannot.
	writeFile(t, filepath.Join(secrets, "tokenharbor-auth-2.json"), `{"provider":"tokenharbor","api_key":"K-th2"}`)
	list := "[" + strings.Join(targets, ",") + "]"
	writeFile(t, filepath.Join(c.home, "config", "theora.json"), fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, list))

	var mu sync.Mutex
	seen := map[string][]cliRequest{}
	_, url := cliServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "oauth2.googleapis.com" {
			fmt.Fprint(w, `{"access_token":"vertex-token","expires_in":3600}`)
			return
		}
		if r.Method != "POST" {
			http.NotFound(w, r) // model lists: the settings give every context window
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		mu.Lock()
		seen[r.Host] = append(seen[r.Host], cliRequest{r, body, time.Now()})
		attempt := len(seen[r.Host])
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case r.Host == "tokenharbor.ai" && r.Header.Get("Authorization") == "Bearer K-th":
			http.Error(w, `{"error":{"message":"model is not supported"}}`, http.StatusBadRequest)
			return
		case r.Host == "inference.coralbricks.ai" && attempt == 1:
			// The connection breaks after some text; the server allows an immediate retry.
			w.Header().Set("Retry-After", "0")
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"discard\"}\n\n")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		if r.Host == "api.openai.com" && attempt == 1 {
			// The provider fails the first stream after some text; it may be retried at once.
			w.Header().Set("Retry-After", "0")
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"discard\"}\n\ndata: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n")
			return
		}
		for _, p := range rows {
			if p.host == r.Host {
				for _, frame := range p.reply {
					if !strings.HasPrefix(frame, "event:") {
						frame = "data: " + frame
					}
					fmt.Fprintf(w, "%s\n\n", frame)
				}
			}
		}
	})
	api := cliConsole(t, c.home, c.profile, url, true)
	resp := api.request("GET", "/api/events", "", "", nil)
	defer resp.Body.Close()
	events := bufio.NewReader(resp.Body)
	readFrame(t, events)
	for i, p := range rows {
		checkProviderConversation(t, api, events, repo, fmt.Sprintf("C-%d", i+1), p, &mu, seen)
	}
	checkUsageReport(t, api, len(rows))
}

// cliProviderRows lists each provider with its account file, the stream it answers, and the
// checks on its second-turn request.
func cliProviderRows(t *testing.T) []cliProvider {
	t.Helper()
	expires := time.Now().Add(time.Hour).Format(time.RFC3339)
	key := cliRSAKey(t)
	account, err := json.Marshal(map[string]string{"type": "service_account", "project_id": "test-project", "private_key_id": "1", "client_email": "test@example.invalid", "private_key": key})
	if err != nil {
		t.Fatal(err)
	}
	rows := []cliProvider{
		{"codex", "gpt-6.2", "api.openai.com", "/v1/responses", "Authorization", "Bearer K-codex", `{"provider":"codex","api_key":"K-codex"}`, "input", cliResponses,
			func(t *testing.T, _ *http.Request, first, second map[string]json.RawMessage) {
				cliCacheKey(t, first, second, `{"ttl":"12h"}`)
				cliEffort(t, second, "reasoning", "high")
				if !bytes.Contains(first["input"], []byte("prompt_cache_breakpoint")) {
					t.Error("no cache breakpoint", string(first["input"]))
				}
			}},
		{"claude", "claude-test", "api.anthropic.com", "/v1/messages", "X-Api-Key", "K-claude", `{"provider":"claude","api_key":"K-claude"}`, "messages", []string{
			"event: message_start\ndata: " + `{"message":{"usage":{"input_tokens":50,"cache_read_input_tokens":40,"cache_creation_input_tokens":10}}}`,
			"event: content_block_start\ndata: " + `{"index":0,"content_block":{"type":"thinking"}}`,
			"event: content_block_delta\ndata: " + `{"index":0,"delta":{"type":"thinking_delta","thinking":"hidden"}}`,
			"event: content_block_stop\ndata: " + `{"index":0}`,
			"event: content_block_start\ndata: " + `{"index":1,"content_block":{"type":"text","text":"one"}}`,
			"event: content_block_delta\ndata: " + `{"index":1,"delta":{"type":"text_delta","text":" two"}}`,
			"event: content_block_stop\ndata: " + `{"index":1}`,
			"event: message_delta\ndata: " + `{"delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
			"event: message_stop\ndata: {}"},
			func(t *testing.T, r *http.Request, first, second map[string]json.RawMessage) {
				cliEffort(t, second, "output_config", "high")
				if r.Header.Get("Authorization") != "" {
					t.Error("API key sent as a bearer token")
				}
				cliClaudeTTL(t, first, second)
			}},
		{"xai", "grok-test", "api.x.ai", "/v1/responses", "Authorization", "Bearer K-xai",
			`{"provider":"xai","access_token":"K-xai","refresh_token":"unused","account_id":"x","expires_at":"` + expires + `"}`, "input", cliResponses,
			func(t *testing.T, r *http.Request, first, second map[string]json.RawMessage) {
				if key := cliCacheKey(t, first, second, ""); r.Header.Get("x-grok-conv-id") != key {
					t.Errorf("x-grok-conv-id %q, cache key %q", r.Header.Get("x-grok-conv-id"), key)
				}
			}},
		{"coral", "test-model", "inference.coralbricks.ai", "/v1/responses", "Authorization", "Bearer K-coral", `{"provider":"coral","api_key":"K-coral"}`, "input", cliResponses,
			func(t *testing.T, _ *http.Request, first, second map[string]json.RawMessage) {
				cliCacheKey(t, first, second, `{"ttl":"30m"}`)
			}},
		{"tokenharbor", "test-model", "tokenharbor.ai", "/v1/responses", "Authorization", "Bearer K-th2", `{"provider":"tokenharbor","api_key":"K-th"}`, "input", cliResponses,
			func(t *testing.T, r *http.Request, first, second map[string]json.RawMessage) {
				cliCacheKey(t, first, second, "")
				if r.Header.Get("x-th-confirm-spend") != "true" {
					t.Error("spend confirmation header missing")
				}
			}},
		{"hive", "test-model", "api-cdn.thehive.ai", "/api/v3/chat/completions", "Authorization", "Bearer K-hive", `{"provider":"hive","api_key":"K-hive"}`, "messages", []string{
			`{"choices":[{"delta":{"reasoning_content":"hidden","content":"one"}}]}`, `{"choices":[{"delta":{"content":" two"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":40}}}`, "[DONE]"},
			func(t *testing.T, _ *http.Request, _, second map[string]json.RawMessage) {
				if string(second["reasoning_effort"]) != `"high"` {
					t.Error("reasoning_effort", string(second["reasoning_effort"]))
				}
			}},
		{"vertex", "test-model", "aiplatform.googleapis.com", "/v1/projects/test-project/locations/global/publishers/google/models/test-model:streamGenerateContent", "Authorization", "Bearer vertex-token",
			`{"provider":"vertex","service_account":` + string(account) + `}`, "contents", []string{
				`{"candidates":[{"content":{"parts":[{"text":"hidden","thought":true},{"text":"one"}]}}]}`, `{"candidates":[{"content":{"parts":[{"text":" two"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":5,"cachedContentTokenCount":40}}`},
			nil},
	}
	return rows
}

// checkProviderConversation runs a two-turn conversation with one provider: the deltas of each
// turn, the number of requests, an immediate retry after Retry-After: 0, and the second turn
// against the first.
func checkProviderConversation(t *testing.T, api *consoleTest, events *bufio.Reader, repo, conv string, p cliProvider, mu *sync.Mutex, seen map[string][]cliRequest) {
	t.Helper()
	start, err := json.Marshal(map[string]any{"repo": repo, "text": "첫 말", "model": map[string]string{"provider": p.id, "model": p.model, "effort": "high"}})
	if err != nil {
		t.Fatal(err)
	}
	api.check("POST", "/api/conversations", string(start), "", nil, 200)
	want := []cliDelta{{Text: "one"}, {Text: " two"}}
	switch p.id {
	case "codex", "coral":
		want = append([]cliDelta{{Text: "discard"}, {Restart: true}}, want...)
	case "tokenharbor":
		want = append([]cliDelta{{Restart: true}}, want...)
	}
	if got := cliTurn(t, events, conv, len(want)); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s first turn deltas %+v", p.id, got)
	}
	api.check("POST", "/api/conversations/"+conv+"/messages", `{"text":"둘째 말"}`, "", nil, 200)
	if got := cliTurn(t, events, conv, 2); !reflect.DeepEqual(got, want[len(want)-2:]) {
		t.Fatalf("%s second turn deltas %+v", p.id, got)
	}
	mu.Lock()
	requests := seen[p.host]
	mu.Unlock()
	asked := 2 // one request per turn, and one more for a first turn that starts over
	if len(want) > 2 {
		asked = 3
	}
	if len(requests) != asked {
		t.Fatalf("%s: %d requests", p.id, len(requests))
	}
	// The broken first stream said Retry-After: 0, so the retry does not wait the default delay.
	if p.id == "codex" || p.id == "coral" {
		if wait := requests[1].at.Sub(requests[0].at); wait > time.Second {
			t.Errorf("%s retried after %v despite Retry-After: 0", p.id, wait)
		}
	}
	t.Run(p.id, func(t *testing.T) { p.checkTurns(t, requests[len(requests)-2], requests[len(requests)-1]) })
}

// checkUsageReport: the usage report has one row per provider with its tokens and cache hits.
func checkUsageReport(t *testing.T, api *consoleTest, providers int) {
	t.Helper()
	// Each format's token counts reach the usage report: two turns, 100 input of which 40 cached, 5 output.
	var report struct {
		Rows []struct {
			ID            string
			Input, Output int
			Cached        *int `json:"cached_input"`
		}
	}
	api.getJSON("/api/usage", &report)
	if len(report.Rows) != providers {
		t.Fatalf("usage rows %+v", report.Rows)
	}
	for _, r := range report.Rows {
		if r.Input != 200 || r.Cached == nil || *r.Cached != 80 || r.Output != 10 {
			t.Errorf("%s usage %d input, %v cached, %d output", r.ID, r.Input, r.Cached, r.Output)
		}
	}
}

func (p cliProvider) checkTurns(t *testing.T, first, second cliRequest) {
	var bodies [2]map[string]json.RawMessage
	for i, req := range []cliRequest{first, second} {
		r := req.r
		if r.URL.Path != p.path || r.Header.Get(p.header) != p.value {
			t.Errorf("request %s %s, %s %q", r.Method, r.URL.Path, p.header, r.Header.Get(p.header))
		}
		if err := json.Unmarshal(req.body, &bodies[i]); err != nil {
			t.Fatal(err)
		}
	}
	var head, next []json.RawMessage
	if json.Unmarshal(cliWithoutCacheMarks(bodies[0][p.history]), &head) != nil || json.Unmarshal(cliWithoutCacheMarks(bodies[1][p.history]), &next) != nil || len(head) == 0 || len(next) <= len(head) {
		t.Fatalf("%s: %s -> %s", p.history, bodies[0][p.history], bodies[1][p.history])
	}
	for i := range head {
		if !bytes.Equal(head[i], next[i]) {
			t.Errorf("changed prefix at %d: %s -> %s", i, head[i], next[i])
		}
	}
	if p.check != nil {
		p.check(t, second.r, bodies[0], bodies[1])
	}
}

// cliWithoutCacheMarks drops Claude's cache_control marks, which move to the newest block each turn.
func cliWithoutCacheMarks(raw json.RawMessage) json.RawMessage {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	var strip func(any)
	strip = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			delete(x, "cache_control")
			for _, e := range x {
				strip(e)
			}
		case []any:
			for _, e := range x {
				strip(e)
			}
		}
	}
	strip(v)
	out, _ := json.Marshal(v)
	return out
}

// cliClaudeTTL checks the long cache mark on the fixed head and the short one on the newest block.
func cliClaudeTTL(t *testing.T, first, second map[string]json.RawMessage) {
	t.Helper()
	var messages []struct {
		Content []struct {
			Cache *struct{ TTL string } `json:"cache_control"`
		}
	}
	if err := json.Unmarshal(second["messages"], &messages); err != nil {
		t.Fatal(err)
	}
	var marks []string
	for _, m := range messages {
		for _, b := range m.Content {
			if b.Cache != nil {
				marks = append(marks, b.Cache.TTL)
			}
		}
	}
	if len(marks) < 2 || marks[0] != "1h" || marks[len(marks)-1] != "5m" {
		t.Errorf("cache marks %v in %s", marks, second["messages"])
	}
}

// cliTurn reads one assistant turn of a conversation: its deltas until the conversation is idle again.
func cliTurn(t *testing.T, events *bufio.Reader, conv string, deltas int) []cliDelta {
	t.Helper()
	var got []cliDelta
	idle := false
	for !idle || len(got) < deltas {
		f := readFrame(t, events)
		var e struct {
			Conversation, Role, Text string
			Restart                  bool
		}
		if json.Unmarshal([]byte(f.Data), &e) != nil || e.Conversation != conv {
			continue
		}
		switch {
		case f.Kind == "delta":
			got = append(got, cliDelta{e.Text, e.Restart})
		case f.Kind == "status" && e.Role == "idle":
			idle = true
		case f.Kind == "status" && e.Role == "error":
			t.Fatalf("%s: %s", conv, f.Data)
		}
	}
	return got
}
