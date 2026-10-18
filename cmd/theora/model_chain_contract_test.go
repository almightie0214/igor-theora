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
