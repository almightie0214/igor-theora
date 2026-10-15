package claude

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

var claudeBackoff = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}

// fableRejected is the 2026-10-10 Fable 429 header set (§17.39 observation).
func fableRejected() http.Header {
	h := http.Header{}
	for key, value := range map[string]string{
		"unified-status": "rejected", "unified-representative-claim": "seven_day_overage_included",
		"unified-7d_oi-utilization": "1.0", "unified-7d_oi-status": "rejected", "unified-7d_oi-reset": "1791374400", "unified-7d_oi-surpassed-threshold": "1.0",
		"unified-7d-utilization": "0.77", "unified-7d-status": "allowed_warning", "unified-7d-reset": "1791374400",
		"unified-5h-utilization": "0.09", "unified-5h-status": "allowed", "unified-5h-reset": "1791000000",
		"unified-overage-status": "rejected", "unified-overage-disabled-reason": "out_of_credits",
	} {
		h.Set("anthropic-ratelimit-"+key, value)
	}
	h.Set("Retry-After", "8417")
	return h
}

func TestClaudeRejectedHeadersMergeQuota(t *testing.T) {
	body := []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit. Please try again later. test-access"}}`)
	result, calls, waits, err := runProviderLimit(t, Options(claudeAuth()), fableRejected(), body, 3)
	var reached *codex.ErrQuotaReached
	if !errors.As(err, &reached) || !errors.Is(err, codex.ErrProviderUnavailable) || calls != 1 || len(waits) != 0 {
		t.Fatalf("calls %d waits %v err %T %v", calls, waits, err, err)
	}
	if strings.Contains(reached.Body, "test-access") || !strings.Contains(reached.Body, "rate_limit_error") {
		t.Fatal("body not scrubbed", reached.Body)
	}
	want := map[string]float64{"5h": 9, "1주": 77, "1주 · Fable": 100}
	for name, q := range map[string]*codex.Quota{"error": &reached.Quota, "response": result.Quota} {
		if q == nil || q.CreditState != "none" || len(q.Windows) != 3 {
			t.Fatalf("%s quota %+v", name, q)
		}
		for _, w := range q.Windows {
			if want[w.Label] != w.UsedPercent || w.ResetsAt.IsZero() {
				t.Fatalf("%s window %+v", name, w)
			}
		}
	}
}

func TestLimitKeepsOtherStatus(t *testing.T) {
	for _, status := range []string{"allowed", "allowed_warning", "rejected", ""} {
		name := status
		if name == "" {
			name = "absent"
		}
		t.Run(name, func(t *testing.T) { assertClaudeStatusBackoffs(t, status) })
	}
	t.Run("xai", assertXAIBackoffs)
	t.Run("allowed succeeds", assertAllowedSucceeds)
	t.Run("xai succeeds", assertXAISucceeds)
}

// Without a window at 100%, even unified-status rejected keeps the backoff.
func assertClaudeStatusBackoffs(t *testing.T, status string) {
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.77")
	if status != "" {
		header.Set("Anthropic-Ratelimit-Unified-Status", status)
		header.Set("Anthropic-Ratelimit-Unified-Reset", "1700000000")
	}
	result, calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, []byte("slow"), 6)
	assertClaudeUnavailable(t, err, calls, waits)
	if result.Quota == nil || len(result.Quota.Windows) != 1 || result.Quota.Windows[0].UsedPercent != 77 {
		t.Fatalf("retry limit lost the 429 quota: %+v", result.Quota)
	}
}

func assertXAIBackoffs(t *testing.T) {
	opts := codex.XAIOptions()
	if opts.Limit != nil {
		t.Fatal("xAI has no limit hook")
	}
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-Status", "rejected")
	header.Set("Anthropic-Ratelimit-Unified-Reset", "1700000000")
	_, calls, waits, err := runProviderLimit(t, opts, header, []byte("slow test-access"), 6)
	assertClaudeUnavailable(t, err, calls, waits)
	if strings.Contains(err.Error(), "test-access") {
		t.Fatal("leaked token")
	}
}

func assertAllowedSucceeds(t *testing.T) {
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-Status", "allowed")
	header.Set("Anthropic-Ratelimit-Unified-Reset", "1700000000")
	_, calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, []byte("slow"), 2)
	if err != nil || calls != 3 || !reflect.DeepEqual(waits, claudeBackoff[:2]) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func assertXAISucceeds(t *testing.T) {
	_, calls, waits, err := runProviderLimit(t, codex.XAIOptions(), nil, []byte("slow"), 1)
	if err != nil || calls != 2 || !reflect.DeepEqual(waits, claudeBackoff[:1]) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func claudeAuth() *codex.Auth {
	return &codex.Auth{
		AccessToken: "test-access", RefreshToken: "test-refresh", IDToken: "test-id",
		Provider: "claude", UserAgent: "claude-cli/test", ExpiresAt: time.Now().Add(time.Hour),
	}
}

func runProviderLimit(t *testing.T, opts codex.Options, header http.Header, body []byte, failures int) (codex.Response, int, []time.Duration, error) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls <= failures {
			writeClaudeLimit(w, header, body)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	var waits []time.Duration
	opts.URL = server.URL
	opts.Decode = func(io.Reader, codex.StreamObserver) (codex.Response, error) {
		return codex.Response{Status: "completed"}, nil
	}
	opts.Wait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	result, err := codex.NewClient(claudeAuth(), opts).Complete(context.Background(), codex.Request{Model: "claude-fable-5-1"})
	return result, calls, waits, err
}

func writeClaudeLimit(w http.ResponseWriter, header http.Header, body []byte) {
	for key, values := range header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(http.StatusTooManyRequests)
	w.Write(body)
}

func assertClaudeUnavailable(t *testing.T, err error, calls int, waits []time.Duration) {
	var reached *codex.ErrQuotaReached
	var exhausted *codex.ErrAccountExhausted
	if errors.As(err, &reached) || errors.As(err, &exhausted) || !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatalf("type %T: %v", err, err)
	}
	if calls != 6 || !reflect.DeepEqual(waits, claudeBackoff) {
		t.Fatalf("calls %d waits %v", calls, waits)
	}
}
