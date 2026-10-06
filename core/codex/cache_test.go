package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCodexBodyEnablesParallelToolCalls(t *testing.T) {
	for _, encode := range []func(Request) ([]byte, error){requestBody, XAIOptions().Encode} {
		for _, tools := range [][]ToolSpec{nil, {{Name: "read_file", Parameters: json.RawMessage(`{"type":"object"}`)}}} {
			raw, err := encode(Request{Tools: tools})
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			if body["parallel_tool_calls"] != true {
				t.Fatalf("parallel calls disabled: %s", raw)
			}
		}
	}
}

func TestCodexCacheKeyStablePerAttempt(t *testing.T) {
	for _, provider := range []string{"codex", "xai"} {
		t.Run(provider, func(t *testing.T) {
			expected := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				want := <-expected
				if body["prompt_cache_key"] != want {
					t.Errorf("cache key = %v; want %s", body["prompt_cache_key"], want)
				}
				if provider == "codex" && r.Header.Get("session_id") != want {
					t.Errorf("session_id = %q; want %q", r.Header.Get("session_id"), want)
				}
				respondText(t, w)
			}))
			defer server.Close()
			opts := CodexOptions(testAuth())
			if provider == "xai" {
				opts = XAIOptions()
			}
			opts.URL = server.URL
			client := NewClient(testAuth(), opts)
			for _, req := range []Request{{RunID: "1", CacheKey: "g/t/a3/implementer"}, {RunID: "2", CacheKey: "g/t/a3/implementer"}, {RunID: "99"}} {
				want := req.CacheKey
				if want == "" {
					want = req.RunID
				}
				expected <- want
				if _, err := client.Complete(context.Background(), req); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
