package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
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
	testHome(t)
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

func caseQuotaNoTargetWindows(t *testing.T) {
	for _, source := range []string{"response", "stored"} {
		for _, shape := range []string{"one", "other model", "two applicable", "chain duplicate"} {
			t.Run(source+"/"+shape, func(t *testing.T) { checkQuotaNoTargetWindows(t, source, shape) })
		}
	}
}

func checkQuotaNoTargetWindows(t *testing.T, source, shape string) {
	var targets quotaTargets
	var windows []codex.QuotaWindow
	body := "over limit"
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		writeClaudeWindows(w, windows)
		w.WriteHeader(429)
		fmt.Fprint(w, body)
	}, noQuotaCall(t))
	p := newQuotaSkipProvider(t, "claude", srv.URL, true, decodeCompleted)
	full := codex.QuotaWindow{Label: "5h", UsedPercent: 106, ResetsAt: p.now().Add(2 * time.Hour), Severity: "rejected"}
	windows = []codex.QuotaWindow{full}
	req := quotaRequest("claude", "claude-opus-5-5")
	switch shape {
	case "other model":
		windows = append(windows, codex.QuotaWindow{Label: "1주 · Fable", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
	case "two applicable":
		full = codex.QuotaWindow{Label: "1주", UsedPercent: 100, ResetsAt: p.now().Add(3 * time.Hour), Severity: "rejected"}
		windows = append(windows, full)
	case "chain duplicate":
		req.Fallback = []codex.Target{{Provider: "claude", Model: "claude-fable-5-1"}}
	}
	if source == "stored" {
		seedQuota(p, "claude", "", windows...)
		body = ""
	}
	_, err := p.Complete(contractContext(t), req)
	assertQuotaStop(t, err, body, []codex.QuotaWindow{full})
	wantCalls := []string{"claude/claude-opus-5-5"}
	if source == "stored" {
		wantCalls = nil
	}
	assertAccountCalls(t, targets.calls, wantCalls)
	assertNotExhausted(t, p, "claude")
}

func writeClaudeWindows(w http.ResponseWriter, windows []codex.QuotaWindow) {
	for _, window := range windows {
		key := map[string]string{"5h": "5h", "1주": "7d", "1주 · Fable": "7d_oi"}[window.Label]
		prefix := "anthropic-ratelimit-unified-" + key
		w.Header().Set(prefix+"-utilization", fmt.Sprint(window.UsedPercent/100))
		w.Header().Set(prefix+"-reset", fmt.Sprint(window.ResetsAt.Unix()))
		w.Header().Set(prefix+"-status", window.Severity)
	}
}

func assertQuotaStop(t *testing.T, err error, body string, windows []codex.QuotaWindow) {
	t.Helper()
	var reached *codex.ErrQuotaReached
	if !errors.As(err, &reached) || !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatalf("want quota stop and provider unavailable, got %T %v", err, err)
	}
	if reached.Body != body || !reflect.DeepEqual(reached.Quota.Windows, windows) {
		t.Fatalf("quota stop %+v, want body %q windows %+v", reached, body, windows)
	}
}

func caseQuotaNoTargetWithoutWindows(t *testing.T) {
	for _, kind := range []string{"http partial", "stream", "empty query", "scoped cleared"} {
		t.Run(kind, func(t *testing.T) { checkQuotaNoTargetWithoutWindows(t, kind) })
	}
	for _, last := range []string{"quota", "stream quota", "request"} {
		t.Run("last "+last, func(t *testing.T) { checkQuotaRequestFact(t, last) })
	}
}

func checkQuotaNoTargetWithoutWindows(t *testing.T, kind string) {
	provider, model := "codex", "fake-model"
	if kind == "scoped cleared" {
		provider, model = "claude", "claude-fable-5-1"
	}
	body := `{"error":{"code":"usage_limit_reached","message":"original usage stop"}}`
	if provider == "claude" {
		body = `{"error":{"details":{"error_code":"usage_limit_reached"},"message":"original usage stop"}}`
	}
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		if kind == "http partial" {
			w.Header().Set("x-codex-primary-used-percent", "50")
			w.Header().Set("x-codex-primary-window-minutes", "300")
			w.Header().Set("x-codex-primary-reset-at", "1893459600")
		}
		if kind == "stream" {
			fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"original stream stop\"}}}\n\n")
			return
		}
		w.WriteHeader(429)
		fmt.Fprint(w, body)
	}, func(w http.ResponseWriter, key string) {
		if provider == "claude" {
			fmt.Fprint(w, `{"limits":[]}`)
		} else {
			fmt.Fprint(w, `{"rate_limit":{}}`)
		}
	})
	p := newQuotaSkipProvider(t, provider, srv.URL, true, nil)
	req := quotaRequest(provider, model)
	if kind == "scoped cleared" {
		seedQuota(p, provider, "", codex.QuotaWindow{Label: "1주 · Fable", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
		req.Fallback = []codex.Target{{Provider: provider, Model: "claude-opus-5-5"}}
		model = "claude-opus-5-5"
	}
	result, err := p.Complete(contractContext(t), req)
	if kind == "stream" {
		body = "original stream stop"
		if len(result.Tried) != 1 || result.Tried[0].ErrorCode != "rate_limit_exceeded" {
			t.Fatal("stream failure lost tried record", result)
		}
	} else {
		body = strings.Replace(body, "usage_limit_reached", "[redacted]", 1)
	}
	assertQuotaStop(t, err, body, nil)
	assertAccountCalls(t, targets.calls, []string{provider + "/" + model, provider + "/quota"})
	p.mu.Lock()
	remaining := p.quotas[provider].Windows
	p.mu.Unlock()
	if len(remaining) != 0 {
		t.Fatal("empty usage query did not replace stored windows", remaining)
	}
}

func checkQuotaRequestFact(t *testing.T, last string) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex-2" && last == "request" {
			w.WriteHeader(400)
			fmt.Fprint(w, "last request refusal")
			return
		}
		if last == "stream quota" {
			fmt.Fprintf(w, "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":%q}}}\n\n", key+" usage stop")
			return
		}
		w.WriteHeader(429)
		fmt.Fprintf(w, `{"error":{"code":"usage_limit_reached","message":%q}}`, key+" usage stop")
	}))
	defer srv.Close()
	p := newFailureCauseProvider(t, srv.URL, false)
	result, err := p.Complete(contractContext(t), quotaRequest("codex", "fake-model"))
	body := `{"error":{"code":"[redacted]","message":"codex-2 usage stop"}}`
	if last == "request" {
		body = `{"error":{"code":"[redacted]","message":"codex usage stop"}}`
	}
	if last == "stream quota" {
		body = "codex-2 usage stop"
		if len(result.Tried) != 2 {
			t.Fatal("lost failed stream attempts", result.Tried)
		}
	}
	assertQuotaStop(t, err, body, nil)
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
}

func caseQuotaLastSelection(t *testing.T) {
	for _, outcome := range []string{"request", "credit", "unsupported"} {
		t.Run(outcome, func(t *testing.T) { checkQuotaLastSelection(t, outcome) })
	}
}

func checkQuotaLastSelection(t *testing.T, outcome string) {
	var targets quotaTargets
	var p *fileProvider
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		if model == "claude-opus-5-5" {
			// A concurrent observation can clear a block while the model request is in flight.
			_, err := p.quota(contractContext(t), "claude")
			if err != nil {
				t.Error(err)
			}
		}
		switch outcome {
		case "credit":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"credit balance is too low"}}`)
		case "unsupported":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"model is not supported"}}`)
		default:
			w.WriteHeader(400)
			fmt.Fprint(w, model+" refused")
		}
	}, func(w http.ResponseWriter, key string) { fmt.Fprint(w, `{"limits":[]}`) })
	p = newQuotaSkipProvider(t, "claude", srv.URL, true, decodeCompleted)
	seedQuota(p, "claude", "", codex.QuotaWindow{Label: "1주 · Fable", UsedPercent: 100, ResetsAt: p.now().Add(10 * time.Minute)})
	_, err := p.Complete(contractContext(t), quotaRequest("claude", "claude-fable-5-1", "claude-opus-5-5"))
	wantCalls := []string{"claude/claude-opus-5-5", "claude/quota"}
	if outcome == "request" {
		var rejected *codex.ErrRequestRejected
		if !errors.As(err, &rejected) || rejected.Body != "claude-fable-5-1 refused" {
			t.Fatalf("old quota observation replaced the last refusal: %T %v", err, err)
		}
		wantCalls = append(wantCalls, "claude/claude-fable-5-1")
	} else {
		until := time.Time{}
		if outcome == "unsupported" {
			until = p.now().Add(time.Hour)
		}
		assertAccountExhausted(t, err, until)
	}
	assertAccountCalls(t, targets.calls, wantCalls)
}

func caseQuotaAndExhaustedTargets(t *testing.T) {
	for _, reason := range []string{"credit: empty", "model_unsupported: unavailable"} {
		for _, quota := range []bool{false, true} {
			t.Run(fmt.Sprint(reason, "/quota=", quota), func(t *testing.T) {
				var targets quotaTargets
				srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
					t.Error("blocked target received request", key, model)
				}, noQuotaCall(t))
				p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
				state := accountState{State: "exhausted", Reason: reason}
				until := time.Time{}
				if strings.HasPrefix(reason, "model_") {
					until = p.now().Add(time.Hour)
					state.Until = until.Format(time.RFC3339)
				}
				p.state.Accounts["codex-2"] = state
				full := codex.QuotaWindow{Label: "5h", UsedPercent: 101, ResetsAt: p.now().Add(2 * time.Hour)}
				if quota {
					seedQuota(p, "codex", "", full)
				} else {
					p.state.Accounts["codex"] = state
				}
				_, err := p.Complete(contractContext(t), quotaRequest("codex", "fake-model"))
				if quota {
					assertQuotaStop(t, err, "", []codex.QuotaWindow{full})
				} else {
					assertAccountExhausted(t, err, until)
				}
				assertAccountCalls(t, targets.calls, nil)
			})
		}
	}
}

func assertAccountExhausted(t *testing.T, err error, until time.Time) {
	t.Helper()
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) || !exhausted.Until.Equal(until) || !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatalf("want exhaustion until %v, got %T %v", until, err, err)
	}
}
