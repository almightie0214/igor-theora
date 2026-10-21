package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseFileProviderFallsToNextModel(t *testing.T) {
	t.Parallel()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.HasPrefix(key, "codex") {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
			return
		}
		if body["model"] != "second" || body["reasoning"].(map[string]any)["effort"] != "low" || body["service_tier"] != nil || !strings.Contains(fmt.Sprint(body["input"]), "same-question") {
			t.Error(body)
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newChainProvider(t, srv.URL)
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(io.MultiWriter(&logs, accountLogSink(func(data []byte) {
		if strings.Contains(string(data), `"msg":"provider model switch"`) {
			cache := readStateFile(t, p.statePath).CacheKeys["same-key"]
			if cache.Model != "second" || cache.Account != "xai" || cache.Accounts["xai"] != "xai" {
				t.Error("model switch INFO preceded destination cache write", cache)
			}
		}
	})), nil))
	resp, err := p.Complete(context.Background(), chainRequest())
	if err != nil || resp.Provider != "xai" || resp.Model != "second" || resp.Account != "xai" {
		t.Fatal(resp, err)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2", "xai"})
	if !strings.Contains(logs.String(), "provider model switch") || !strings.Contains(logs.String(), "codex/first@codex-2") || !strings.Contains(logs.String(), "xai/second@xai") {
		t.Fatal(logs.String())
	}
}

func chainRequest() codex.Request {
	req := switchRequest()
	req.Provider, req.Model, req.Effort = "codex", "first", "high"
	req.Fallback = []codex.Target{{Provider: "xai", Model: "second", Effort: "low", ServiceTier: "default"}, {Provider: "codex", Model: "third", Effort: "xhigh", ServiceTier: "priority"}}
	return req
}

// The configuration's Claude cache time reaches the request boundaries and the
// response, and a reload changes the next request of the same open run (§8.2).
func caseFileProviderCacheTTL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, provider, initial, reload string }{
		{"claude 5m", "claude", "5m", "1h"},
		{"claude 1h", "claude", "1h", "5m"},
		{"codex", "codex", "5m", "1h"},
		{"xai", "xai", "1h", "5m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				bodies = append(bodies, body)
			}))
			defer srv.Close()
			p := newAccountProvider(t, tc.provider, srv.URL)
			applied := func(ttl string) string {
				if tc.provider != "claude" {
					return "" // other providers decide their own cache time
				}
				return ttl
			}
			for _, ttl := range []string{tc.initial, tc.reload} {
				p.setCacheTTL(ttl)
				resp, err := p.Complete(context.Background(), cacheTTLRequest(tc.provider))
				if err != nil || resp.Status != "completed" || resp.CacheTTL != applied(ttl) {
					t.Fatalf("claude_ttl %q: %+v, %v", ttl, resp, err)
				}
			}
			// The three boundaries repeat the applied time; other providers keep none.
			want := []string{}
			for _, ttl := range []string{tc.initial, tc.reload} {
				for i := 0; i < 3 && applied(ttl) != ""; i++ {
					want = append(want, applied(ttl))
				}
			}
			if got := append(cacheTTLs(bodies[0]), cacheTTLs(bodies[1])...); strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("boundaries %v; want %v", got, want)
			}
		})
	}
}

func cacheTTLRequest(provider string) codex.Request {
	req := switchRequest()
	req.Provider, req.Model, req.Instructions = provider, "fake-model", "rules"
	req.Items = []codex.Item{
		{Kind: "message", Role: "user", Text: "same-question"},
		{Kind: "function_call", CallID: "c", Name: "read_file", Arguments: `{}`},
		{Kind: "function_call_output", CallID: "c", Output: "contents"},
	}
	return req
}

// cacheTTLs lists every cache time the encoded body asks the provider to use.
func cacheTTLs(body map[string]any) []string {
	var values []string
	blocks, _ := body["system"].([]any)
	messages, _ := body["messages"].([]any)
	for _, msg := range messages {
		content, _ := msg.(map[string]any)["content"].([]any)
		blocks = append(blocks, content...)
	}
	for _, block := range blocks {
		if control, ok := block.(map[string]any)["cache_control"].(map[string]any); ok {
			values = append(values, fmt.Sprint(control["ttl"]))
		}
	}
	return values
}

func newChainProvider(t *testing.T, endpoint string) *fileProvider {
	p := newAccountProvider(t, "codex", endpoint)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, endpoint, nil)
	}
	for n := 1; n <= 2; n++ {
		key := accountKey("xai", n)
		path := filepath.Join(p.dir, accountFileName("xai", n, ".json"))
		writeProviderLogin(t, path, "xai", key, p.now().Add(24*time.Hour), p.now())
		p.files[key] = &providerFile{path: path}
		if _, err := p.loadClient("xai", p.files[key]); err != nil {
			t.Fatal(err)
		}
		switchClient(p, key, endpoint, nil)
	}
	return p
}
