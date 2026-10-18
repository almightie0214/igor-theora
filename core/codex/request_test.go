package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func testAuth() *Auth {
	return &Auth{AccessToken: "test-access", RefreshToken: "test-refresh", IDToken: "test-id", AccountID: "acct", ExpiresAt: time.Now().Add(time.Hour)}
}

func respondText(t *testing.T, w http.ResponseWriter) {
	raw, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Error(err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Write(raw)
}

func TestRequestBodyMatchesDesign(t *testing.T) {
	request := Request{Provider: "codex", Model: "chosen-model", Effort: "chosen-effort", Instructions: "rules", RunID: "g/t/a1/implement",
		Items: []Item{
			{Kind: "message", Role: "user", Text: "hello"}, {Kind: "message", Role: "assistant", Text: "answer"},
			{Kind: "function_call", CallID: "c", Name: "read", Arguments: `{"path":"x"}`},
			{Kind: "function_call_output", CallID: "c", Output: "contents"},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque","id":"rs1","summary":[]}`)},
		}, Tools: []ToolSpec{{Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)}},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error(r.Method)
		}
		for key, want := range map[string]string{"Authorization": "Bearer test-access", "ChatGPT-Account-ID": "acct", "Content-Type": "application/json", "Accept": "text/event-stream", "OpenAI-Beta": "responses=experimental", "Originator": "codex_cli_rs", "User-Agent": "codex_cli_rs", "session_id": request.RunID} {
			if got := r.Header.Get(key); got != want {
				t.Errorf("header %s = %q want %q", key, got, want)
			}
		}
		var got, want any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		json.Unmarshal([]byte(`{"model":"chosen-model","instructions":"rules","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]},{"type":"function_call","call_id":"c","name":"read","arguments":"{\"path\":\"x\"}"},{"type":"function_call_output","call_id":"c","output":"contents"},{"type":"reasoning","encrypted_content":"opaque","id":"rs1","summary":[]}],"tools":[{"type":"function","name":"read","description":"read a file","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]},"strict":false}],"tool_choice":"auto","parallel_tool_calls":true,"prompt_cache_key":"g/t/a1/implement","reasoning":{"effort":"chosen-effort","summary":"auto"},"store":false,"stream":true,"include":["reasoning.encrypted_content"]}`), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("body mismatch: %#v", got)
		}
		respondText(t, w)
	}))
	defer s.Close()
	for _, preset := range []bool{false, true} {
		auth := testAuth()
		opts := Options{}
		if preset {
			opts = CodexOptions(auth)
			if opts.URL != "https://chatgpt.com/backend-api/codex/responses" {
				t.Fatal(opts.URL)
			}
		}
		opts.URL = s.URL
		response, err := NewClient(auth, opts).Complete(context.Background(), request)
		if err != nil || response.Status != "completed" {
			t.Fatalf("preset %t: %+v %v", preset, response, err)
		}
	}
}

func TestLiveSmoke(t *testing.T) {
	if os.Getenv("THEORA_LIVE") != "1" {
		t.Skip("THEORA_LIVE is not set")
	}
	auth, err := LoadAuth("../../.theora/config/codex-auth.json")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	response, err := NewClient(auth, Options{}).Complete(ctx, Request{Model: "gpt-6.1-sol", Effort: "high", RunID: "live-smoke", Items: []Item{{Kind: "message", Role: "user", Text: "respond with the single word pong"}}})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != "completed" || len(response.Items) == 0 {
		t.Fatal("no completed response")
	}
	for _, item := range response.Items {
		if item.Kind == "message" && item.Text == "pong" {
			return
		}
	}
	t.Fatal("response did not contain the single word pong")
}
