package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

// quotaTargets records "<account>/<model>" for model requests and
// "<account>/quota" for usage queries.
type quotaTargets struct {
	calls []string
}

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

// connectQuotaClient points one account at endpoint, including its usage
// query. A nil decode keeps the provider stream decoder.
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

// newQuotaSkipProvider has the provider's two accounts, or only the first.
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

func seedQuota(p *fileProvider, key, state string, windows ...codex.QuotaWindow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.quotas[key] = codex.Quota{CreditState: state, Windows: windows}
}

func quotaRequest(provider string, models ...string) codex.Request {
	req := switchRequest()
	req.Provider, req.Model = provider, models[0]
	for _, model := range models[1:] {
		req.Fallback = append(req.Fallback, codex.Target{Provider: provider, Model: model})
	}
	return req
}

func completeTo(t *testing.T, p *fileProvider, req codex.Request, account, model string) {
	result, err := p.Complete(context.Background(), req)
	if err != nil || result.Status != "completed" || result.Account != account || result.Model != model {
		t.Fatalf("want %s/%s, got %+v %v", account, model, result, err)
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

func noModelCall(t *testing.T) func(http.ResponseWriter, string, string) {
	return func(w http.ResponseWriter, key, model string) {
		t.Error("unexpected model request", key, model)
	}
}

func noQuotaCall(t *testing.T) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, key string) { t.Error("unexpected usage query", key) }
}

func TestScopedWindowSkipsOnlyThatModel(t *testing.T) {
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
	// One INFO when the (account, model) decision starts, none per request.
	if n := strings.Count(logs.String(), `"msg":"provider quota skip"`); n != 1 || !strings.Contains(logs.String(), `"window":"1주 · Fable"`) {
		t.Fatal("skip INFO", n, logs.String())
	}
}

// fableRejectedHeader is the observed 2026-10-10 Fable 429 (§17.39).
func fableRejectedHeader(w http.ResponseWriter, reset time.Time) {
	stamp := fmt.Sprint(reset.Unix())
	for key, value := range map[string]string{
		"unified-status": "rejected", "unified-representative-claim": "seven_day_overage_included",
		"unified-7d_oi-utilization": "1.0", "unified-7d_oi-status": "rejected", "unified-7d_oi-reset": stamp,
		"unified-7d-utilization": "0.77", "unified-7d-status": "allowed_warning", "unified-7d-reset": stamp,
		"unified-5h-utilization": "0.09", "unified-5h-status": "allowed", "unified-5h-reset": stamp,
		"unified-overage-status": "rejected", "unified-overage-disabled-reason": "out_of_credits",
	} {
		w.Header().Set("anthropic-ratelimit-"+key, value)
	}
	w.Header().Set("Retry-After", "8417")
	w.WriteHeader(http.StatusTooManyRequests)
	fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit. Please try again later."}}`)
}

func TestFableQuotaThenOpusSameAccount(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	var p *fileProvider
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		if strings.Contains(model, "fable") {
			fableRejectedHeader(w, p.now().Add(3*time.Hour))
		}
	}, noQuotaCall(t))
	p = newQuotaSkipProvider(t, "claude", srv.URL, true, decodeCompleted)
	req := quotaRequest("claude", "claude-fable-5-1", "claude-opus-5-5")
	completeTo(t, p, req, "claude", "claude-opus-5-5")
	assertAccountCalls(t, targets.calls, []string{"claude/claude-fable-5-1", "claude/claude-opus-5-5"})
	completeTo(t, p, req, "claude", "claude-opus-5-5")
	assertAccountCalls(t, targets.calls, []string{"claude/claude-fable-5-1", "claude/claude-opus-5-5", "claude/claude-opus-5-5"})
	assertNotExhausted(t, p, "claude")
	p.mu.Lock()
	q := p.quotas["claude"]
	p.mu.Unlock()
	if q.CreditState != "none" || len(q.Windows) != 3 {
		t.Fatal("429 headers not merged", q)
	}
}

func TestBlockedTargetsResult(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"usage+rejected", "rejected", "failed", "context"} {
		t.Run(mode, func(t *testing.T) { checkBlockedResult(t, mode) })
	}
}

func checkBlockedResult(t *testing.T, mode string) {
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		switch mode {
		case "failed":
			sendFailed(w, "usage_limit_reached", key+" used")
		case "context":
			sendFailed(w, "context_length_exceeded", "too long")
		default:
			w.WriteHeader(400)
			fmt.Fprint(w, key+" rejected")
		}
	}, func(w http.ResponseWriter, key string) { w.WriteHeader(503) })
	p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	reset := p.now().Add(30 * time.Minute)
	if mode == "usage+rejected" {
		seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: reset})
	}
	result, err := p.Complete(context.Background(), quotaRequest("codex", "fake-model"))
	checkBlockedOutcome(t, mode, result, err, reset, targets.calls)
}

// checkBlockedOutcome asserts the Complete result for one blocked-target mode.
func checkBlockedOutcome(t *testing.T, mode string, result codex.Response, err error, reset time.Time, calls []string) {
	var exhausted *codex.ErrAccountExhausted
	var rejected *codex.ErrProviderRejected
	switch mode {
	case "usage+rejected":
		if !errors.As(err, &exhausted) || !exhausted.Until.Equal(reset) {
			t.Fatal("usage reset lost behind a rejection", err)
		}
		assertAccountCalls(t, calls, []string{"codex-2/fake-model"})
	case "rejected":
		if !errors.As(err, &rejected) || rejected.Body != "codex-2 rejected" {
			t.Fatal("last rejection lost", err)
		}
	default:
		checkFailedOutcome(t, mode, result, err, calls)
	}
}

// checkFailedOutcome asserts the SSE failed modes: a usage failure is not
// returned as failed, a context failure is returned unchanged.
func checkFailedOutcome(t *testing.T, mode string, result codex.Response, err error, calls []string) {
	var exhausted *codex.ErrAccountExhausted
	switch mode {
	case "failed":
		// Both usage stops queried once (503) and stayed transient.
		if !errors.As(err, &exhausted) || !exhausted.Until.IsZero() || result.Status == "failed" || len(result.Tried) != 2 {
			t.Fatal("usage failed response returned as failed", result, err)
		}
		assertAccountCalls(t, calls, []string{"codex/fake-model", "codex/quota", "codex-2/fake-model", "codex-2/quota"})
	case "context":
		if err != nil || result.Status != "failed" || result.ErrorCode != "context_length_exceeded" {
			t.Fatal("context failure changed", result, err)
		}
		assertAccountCalls(t, calls, []string{"codex/fake-model"})
	}
}

func TestAccountWindowSkipsAllModels(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) { sendCompleted(w) }, noQuotaCall(t))
	p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
	completeTo(t, p, quotaRequest("codex", "first", "third"), "codex-2", "first")
	assertAccountCalls(t, targets.calls, []string{"codex-2/first"})
	assertNotExhausted(t, p, "codex")
}

func TestWindowPastResetIsIgnored(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) { sendCompleted(w) }, noQuotaCall(t))
	p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	for _, reset := range []time.Time{p.now().Add(-time.Second), p.now()} {
		seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: reset})
		completeTo(t, p, quotaRequest("codex", "first"), "codex", "first")
	}
	assertAccountCalls(t, targets.calls, []string{"codex/first", "codex/first"})
}

func TestZeroResetWindowIsIgnored(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {}, noQuotaCall(t))
	p := newQuotaSkipProvider(t, "xai", srv.URL, false, decodeCompleted)
	seedQuota(p, "xai", "", codex.QuotaWindow{Label: "요청", UsedPercent: 100})
	completeTo(t, p, quotaRequest("xai", "grok-test"), "xai", "grok-test")
	assertAccountCalls(t, targets.calls, []string{"xai/grok-test"})
}

func writeCredits(t *testing.T, p *fileProvider, body string, stamp time.Time) {
	path := filepath.Join(p.dir, "credits.json")
	writeTestFile(t, path, body)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestCreditsSettingKeepsTarget(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) { sendCompleted(w) }, noQuotaCall(t))
	p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	stamp := p.now()
	for _, step := range []struct {
		credits, state, want string
	}{
		{"", "usable", "codex-2"}, // no file: credits are not used
		{`{"codex":true}`, "usable", "codex"},
		{`{"codex":true}`, "", "codex"},
		{`{"codex":true}`, "none", "codex-2"},
		{`{"codex":false}`, "usable", "codex-2"},
		{`{"claude":true}`, "usable", "codex-2"},
		{`{"codex":`, "usable", "codex-2"}, // invalid: read as missing
	} {
		stamp = stamp.Add(time.Minute)
		if step.credits != "" {
			writeCredits(t, p, step.credits, stamp)
		}
		seedQuota(p, "codex", step.state, codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
		completeTo(t, p, quotaRequest("codex", "first"), step.want, "first")
	}
	// The setting is read again only when its mtime changes.
	writeCredits(t, p, `{"codex":true}`, stamp)
	completeTo(t, p, quotaRequest("codex", "first"), "codex-2", "first")
	writeCredits(t, p, `{"codex":true}`, stamp.Add(time.Minute))
	completeTo(t, p, quotaRequest("codex", "first"), "codex", "first")
	// Both accounts are full. A provider-name key applies only to that account.
	seedQuota(p, "codex-2", "usable", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
	writeCredits(t, p, `{"codex":true}`, stamp.Add(2*time.Minute))
	completeTo(t, p, quotaRequest("codex", "first"), "codex", "first")
	writeCredits(t, p, `{"codex-2":true}`, stamp.Add(3*time.Minute))
	completeTo(t, p, quotaRequest("codex", "first"), "codex-2", "first")
	p.mu.Lock()
	_, firstSkip := p.quotaSkip("codex", "codex", "first", p.now())
	_, secondSkip := p.quotaSkip("codex", "codex-2", "first", p.now())
	p.mu.Unlock()
	if !firstSkip || secondSkip {
		t.Fatal("credits leaked between accounts", firstSkip, secondSkip)
	}
}

func TestTransientQuotaTriesNextTarget(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	first := true
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		if key == "xai" && first {
			first = false
			w.Header().Set("x-ratelimit-limit-tokens", "100")
			w.Header().Set("x-ratelimit-remaining-tokens", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}, func(w http.ResponseWriter, key string) {
		fmt.Fprint(w, `{"config":{"creditUsagePercent":72,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","end":"2030-01-05T00:00:00Z"}}}`)
	})
	p := newQuotaSkipProvider(t, "xai", srv.URL, false, decodeCompleted)
	req := quotaRequest("xai", "grok-test")
	completeTo(t, p, req, "xai-2", "grok-test")
	completeTo(t, p, req, "xai", "grok-test")
	assertAccountCalls(t, targets.calls, []string{"xai/grok-test", "xai/quota", "xai-2/grok-test", "xai/grok-test"})
	assertNotExhausted(t, p, "xai")
}

func TestCodexLimitBodyQueriesQuota(t *testing.T) {
	t.Parallel()
	for _, used := range []int{100, 99} {
		t.Run(fmt.Sprint(used), func(t *testing.T) { checkLimitBodyQuery(t, used) })
	}
}

func checkLimitBodyQuery(t *testing.T, used int) {
	var targets quotaTargets
	var p *fileProvider
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {
		if key == "codex" {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
			return
		}
		sendCompleted(w)
	}, func(w http.ResponseWriter, key string) {
		fmt.Fprintf(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":%d,"limit_window_seconds":18000,"reset_at":%d}}}`, used, p.now().Add(time.Hour).Unix())
	})
	p = newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	start := p.now()
	req := quotaRequest("codex", "first")
	completeTo(t, p, req, "codex-2", "first")
	completeTo(t, p, req, "codex-2", "first")
	want := []string{"codex/first", "codex/quota", "codex-2/first", "codex-2/first"}
	if used == 99 {
		// Transient: the next request tries codex again, without a second
		// query inside the minute; the query returns after the minute.
		want = []string{"codex/first", "codex/quota", "codex-2/first", "codex/first", "codex-2/first"}
		assertAccountCalls(t, targets.calls, want)
		later := start.Add(time.Minute)
		p.now = func() time.Time { return later }
		completeTo(t, p, req, "codex-2", "first")
		want = append(want, "codex/first", "codex/quota", "codex-2/first")
	}
	assertAccountCalls(t, targets.calls, want)
	assertNotExhausted(t, p, "codex")
}

func TestAllTargetsSkippedReturnsEarliestReset(t *testing.T) {
	t.Parallel()
	for _, window := range []time.Duration{40 * time.Minute, 2 * time.Hour} {
		t.Run(window.String(), func(t *testing.T) {
			var targets quotaTargets
			srv := targets.server(t, noModelCall(t), noQuotaCall(t))
			p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
			reset := p.now().Add(window)
			cooldown := p.now().Add(time.Hour)
			seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: reset})
			p.mu.Lock()
			p.state.Accounts["codex-2"] = accountState{State: "exhausted", Until: cooldown.Format(time.RFC3339), Reason: "model_unsupported: m"}
			p.mu.Unlock()
			_, err := p.Complete(context.Background(), quotaRequest("codex", "first", "third"))
			want := reset
			if cooldown.Before(reset) {
				want = cooldown
			}
			var exhausted *codex.ErrAccountExhausted
			if !errors.As(err, &exhausted) || !exhausted.Until.Equal(want) || !errors.Is(err, codex.ErrProviderUnavailable) {
				t.Fatal("earliest reset missing", err)
			}
			if !reflect.DeepEqual(targets.calls, []string(nil)) {
				t.Fatal("skipped targets were contacted", targets.calls)
			}
		})
	}
}
