package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func (q *quotaTargets) server(t *testing.T, model func(http.ResponseWriter, string, string), quota func(http.ResponseWriter, string)) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		if r.URL.Path == "/quota" {
			q.calls = append(q.calls, key+"/quota")
			quota(w, key)
			return
		}
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		q.calls = append(q.calls, key+"/"+body.Model)
		model(w, key, body.Model)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func caseScopedWindowSkipsOnlyThatModel(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {}, noQuotaCall(t))
	p := newQuotaSkipProvider(t, "claude", srv.URL, true, decodeCompleted)
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	seedQuota(p, "claude", "", codex.QuotaWindow{Label: "1주 · Fable", UsedPercent: 100, ResetsAt: p.now().Add(3 * time.Hour)},
		codex.QuotaWindow{Label: "1주", UsedPercent: 77, ResetsAt: p.now().Add(3 * time.Hour)})
	req := quotaRequest("claude", "claude-fable-5-1", "claude-opus-5-5")
	completeTo(t, p, req, "claude", "claude-opus-5-5")
	completeTo(t, p, req, "claude", "claude-opus-5-5")
	assertAccountCalls(t, targets.calls, []string{"claude/claude-opus-5-5", "claude/claude-opus-5-5"})
	assertNotExhausted(t, p, "claude")
	if state := readStateFile(t, p.statePath).Accounts["claude"]; state.State != "active" || state.Until != "" {
		t.Fatal("success state changed", state)
	}

	if n := strings.Count(logs.String(), `"msg":"provider quota skip"`); n != 1 || !strings.Contains(logs.String(), `"window":"1주 · Fable"`) {
		t.Fatal("skip INFO", n, logs.String())
	}
}

func assertNotExhausted(t *testing.T, p *fileProvider, key string) {
	p.mu.Lock()
	state := p.state.Accounts[key]
	p.mu.Unlock()
	if state.State == "exhausted" || state.Until != "" {
		t.Fatal("usage wrote an account cooldown", key, state)
	}
}

func completeTo(t *testing.T, p *fileProvider, req codex.Request, account, model string) {
	result, err := p.Complete(context.Background(), req)
	if err != nil || result.Status != "completed" || result.Account != account || result.Model != model {
		t.Fatalf("want %s/%s, got %+v %v", account, model, result, err)
	}
}

func connectQuotaClient(p *fileProvider, key, endpoint string, decode func(io.Reader) (codex.Response, error)) {
	file := p.files[key]
	opts := codex.CodexOptions(file.auth)
	switch file.auth.Provider {
	case "xai":
		opts = codex.XAIOptions()
	case "claude":
		opts = claude.Options(file.auth)
	}
	opts.URL, opts.TokenURL, opts.QuotaURL = endpoint+"/model", endpoint+"/token", endpoint+"/quota"
	opts.Now = func() time.Time { return p.now() }
	opts.Wait = func(context.Context, time.Duration) error { return nil }
	opts.Logger = p.logger
	if decode != nil {
		opts.Decode = func(r io.Reader, _ codex.StreamObserver) (codex.Response, error) { return decode(r) }
	}
	file.current = codex.NewClient(file.auth, opts)
}

func decodeCompleted(r io.Reader) (codex.Response, error) {
	_, err := io.Copy(io.Discard, r)
	return codex.Response{Status: "completed"}, err
}

func newQuotaSkipProvider(t *testing.T, name, endpoint string, single bool, decode func(io.Reader) (codex.Response, error)) *fileProvider {
	p := newAccountProvider(t, name, endpoint)
	if single {
		if err := os.Remove(p.files[name+"-2"].path); err != nil {
			t.Fatal(err)
		}
		delete(p.files, name+"-2")
	}
	for _, key := range []string{name, name + "-2"} {
		if p.files[key] != nil {
			connectQuotaClient(p, key, endpoint, decode)
		}
	}
	return p
}

func noQuotaCall(t *testing.T) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, key string) { t.Error("unexpected usage query", key) }
}

func quotaRequest(provider string, models ...string) codex.Request {
	req := switchRequest()
	req.Provider, req.Model = provider, models[0]
	for _, model := range models[1:] {
		req.Fallback = append(req.Fallback, codex.Target{Provider: provider, Model: model})
	}
	return req
}

func seedQuota(p *fileProvider, key, state string, windows ...codex.QuotaWindow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.quotas[key] = codex.Quota{CreditState: state, Windows: windows}
}

type quotaTargets struct {
	calls []string
}
