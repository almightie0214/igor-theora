package codex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestXAIOptionsMatchDesign(t *testing.T) {
	opts := XAIOptions()
	if opts.URL != "https://api.x.ai/v1/responses" || len(opts.Headers("run-7")) != 0 {
		t.Fatalf("wrong xAI preset: %+v", opts)
	}
	for _, tc := range []struct {
		name  string
		tools []ToolSpec
	}{
		{name: "nil tools"},
		{name: "empty tools", tools: []ToolSpec{}},
		{name: "with tools", tools: []ToolSpec{{Name: "read", Parameters: json.RawMessage(`{"type":"object"}`)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := opts.Encode(Request{Tools: tc.tools})
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			choice, present := body["tool_choice"]
			if len(tc.tools) == 0 {
				if present {
					t.Fatalf("tool_choice must be absent without tools: %s", raw)
				}
			} else if !present || choice != "auto" {
				t.Fatalf("tool_choice must be auto with tools: %s", raw)
			}
		})
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			t.Errorf("request: %s %s", r.Method, r.URL.Path)
		}
		for _, key := range []string{"ChatGPT-Account-ID", "OpenAI-Beta", "Originator", "session_id"} {
			if _, present := r.Header[http.CanonicalHeaderKey(key)]; present {
				t.Errorf("unexpected Codex header %s", key)
			}
		}
		for key, want := range map[string]string{"Authorization": "Bearer test-access", "Content-Type": "application/json", "Accept": "text/event-stream"} {
			if r.Header.Get(key) != want {
				t.Errorf("header %s: %q", key, r.Header.Get(key))
			}
		}
		var got, want any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		json.Unmarshal([]byte(`{"model":"selected-grok","instructions":"rules","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"reasoning","encrypted_content":"opaque","summary":[]},{"type":"function_call","call_id":"c","name":"read","arguments":"{}"},{"type":"function_call_output","call_id":"c","output":"contents"}],"tools":[{"type":"function","name":"read","description":"read file","parameters":{"type":"object"},"strict":false}],"tool_choice":"auto","parallel_tool_calls":true,"prompt_cache_key":"run-7","reasoning":{"effort":"high","summary":"auto"},"store":false,"stream":true}`), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("body mismatch: %#v", got)
		}
		raw, err := os.ReadFile("testdata/function.sse")
		if err != nil {
			t.Error(err)
		}
		w.Write(raw)
	}))
	defer s.Close()
	opts.URL = s.URL + "/v1/responses"
	auth := testAuth()
	auth.Provider, auth.AccountID = "xai", ""
	resp, err := NewClient(auth, opts).Complete(context.Background(), Request{
		Provider: "xai", Model: "selected-grok", Effort: "high", Instructions: "rules", RunID: "run-7",
		Items: []Item{{Kind: "message", Role: "user", Text: "hello"},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque","summary":[]}`)},
			{Kind: "function_call", CallID: "c", Name: "read", Arguments: "{}"},
			{Kind: "function_call_output", CallID: "c", Output: "contents"}},
		Tools: []ToolSpec{{Name: "read", Description: "read file", Parameters: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil || resp.Status != "completed" || resp.Usage != (Usage{31, 7, 16}) || len(resp.Items) != 2 {
		t.Fatalf("%+v %v", resp, err)
	}
	assertFunctionItems(t, resp.Items)
}

func TestOptionsHooks(t *testing.T) {
	for _, status := range []int{200, 400} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if string(body) != `{"custom":true}` || r.Header.Get("X-Protocol") != "run-9" {
					t.Errorf("hook request: %s %v", body, r.Header)
				}
				for key, want := range map[string]string{"Authorization": "Bearer test-access", "Content-Type": "application/json", "Accept": "text/event-stream"} {
					if r.Header.Get(key) != want {
						t.Errorf("required header %s changed", key)
					}
				}
				w.WriteHeader(status)
				w.Write([]byte("custom response test-access"))
			}))
			defer s.Close()
			decoded := false
			opts := Options{URL: s.URL,
				Encode: func(req Request) ([]byte, error) {
					if req.Provider != "custom" {
						t.Error("encoder did not receive request")
					}
					return []byte(`{"custom":true}`), nil
				},
				Headers: func(run string) map[string]string {
					return map[string]string{"X-Protocol": run, "Authorization": "wrong", "Content-Type": "wrong", "Accept": "wrong"}
				},
				Decode: func(r io.Reader, _ StreamObserver) (Response, error) {
					decoded = true
					body, err := io.ReadAll(r)
					return Response{Status: "failed", Error: string(body)}, err
				},
			}
			resp, err := NewClient(testAuth(), opts).Complete(context.Background(), Request{Provider: "custom", RunID: "run-9"})
			if status == 200 {
				if err != nil || !decoded || resp.Status != "failed" || resp.Error != "custom response [redacted]" {
					t.Fatalf("%+v %v decoded=%t", resp, err, decoded)
				}
			} else {
				var rejected *ErrProviderRejected
				if decoded || !errors.As(err, &rejected) || rejected.Status != 400 || rejected.Body != "custom response [redacted]" {
					t.Fatalf("%v decoded=%t", err, decoded)
				}
			}
		})
	}
}

func TestOptionsHookErrors(t *testing.T) {
	encodeErr, decodeErr := errors.New("encode failed"), errors.New("decode failed")
	client := NewClient(testAuth(), Options{Encode: func(Request) ([]byte, error) { return nil, encodeErr }})
	if _, err := client.Complete(context.Background(), Request{}); !errors.Is(err, encodeErr) {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("custom")) }))
	defer s.Close()
	client = NewClient(testAuth(), Options{URL: s.URL, Decode: func(io.Reader, StreamObserver) (Response, error) { return Response{}, decodeErr }})
	if _, err := client.Complete(context.Background(), Request{}); !errors.Is(err, decodeErr) {
		t.Fatal(err)
	}
}

func TestLiveSmokeXAI(t *testing.T) {
	if os.Getenv("THEORA_LIVE") != "1" {
		t.Skip("THEORA_LIVE is not set")
	}
	auth, err := LoadAuth("../../.theora/config/xai-auth.json")
	if errors.Is(err, ErrNotLoggedIn) {
		t.Skip("xai-auth.json is absent")
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	resp, err := NewClient(auth, XAIOptions()).Complete(ctx, Request{Provider: "xai", Model: "grok-4.5", Effort: "high", RunID: "live-smoke-xai",
		Items: []Item{{Kind: "message", Role: "user", Text: "respond with the single word pong"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "completed" {
		t.Fatalf("status %s: %s", resp.Status, resp.Error)
	}
	for _, item := range resp.Items {
		if item.Kind == "message" && item.Text == "pong" {
			return
		}
	}
	t.Fatal("response did not contain the single word pong")
}
