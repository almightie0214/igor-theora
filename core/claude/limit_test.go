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

func TestClaudeUnifiedRejectedIsExhausted(t *testing.T) {
	t.Run("reset", assertClaudeRejectedReset)
	t.Run("missing reset", assertClaudeMissingReset)
	t.Run("invalid reset", assertClaudeInvalidReset)
}

func assertClaudeRejectedReset(t *testing.T) {
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-Status", "rejected")
	header.Set("Anthropic-Ratelimit-Unified-Reset", "1700000000")
	header.Set("Retry-After", "30")
	body := []byte(`{"error":{"message":"later test-id"},"access_token":"test-access"}`)
	calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, body, 3)
	assertClaudeExhausted(t, err, time.Unix(1700000000, 0).UTC(), calls, 1, waits)
	if strings.Contains(exposedClaude(err), "test-access") || strings.Contains(exposedClaude(err), "test-id") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatal("secret not removed")
	}
}

func assertClaudeMissingReset(t *testing.T) {
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-Status", "rejected")
	calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, []byte(`{"access_token":"test-access","message":"test-id"}`), 3)
	assertClaudeExhausted(t, err, time.Time{}, calls, 1, waits)
	if strings.Contains(exposedClaude(err), "test-access") || strings.Contains(exposedClaude(err), "test-id") {
		t.Fatal("secret not removed")
	}
}

func assertClaudeInvalidReset(t *testing.T) {
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-Status", "rejected")
	header.Set("Anthropic-Ratelimit-Unified-Reset", "soon")
	calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, nil, 3)
	assertClaudeExhausted(t, err, time.Time{}, calls, 1, waits)
}

func TestLimitKeepsOtherStatus(t *testing.T) {
	for _, status := range []string{"allowed", "allowed_warning", ""} {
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

func assertClaudeStatusBackoffs(t *testing.T, status string) {
	header := http.Header{}
	if status != "" {
		header.Set("Anthropic-Ratelimit-Unified-Status", status)
		header.Set("Anthropic-Ratelimit-Unified-Reset", "1700000000")
	}
	calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, []byte("slow"), 6)
	assertClaudeExhausted(t, err, time.Time{}, calls, 6, waits)
	if !reflect.DeepEqual(waits, claudeBackoff) {
		t.Fatalf("waits %v", waits)
	}
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		t.Fatal("non-rejected status must keep backoff")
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
	calls, waits, err := runProviderLimit(t, opts, header, []byte("slow test-access"), 6)
	assertClaudeExhausted(t, err, time.Time{}, calls, 6, waits)
	if !reflect.DeepEqual(waits, claudeBackoff) {
		t.Fatalf("waits %v", waits)
	}
	if strings.Contains(exposedClaude(err), "test-access") {
		t.Fatal("leaked token")
	}
}

func assertAllowedSucceeds(t *testing.T) {
	header := http.Header{}
	header.Set("Anthropic-Ratelimit-Unified-Status", "allowed")
	header.Set("Anthropic-Ratelimit-Unified-Reset", "1700000000")
	calls, waits, err := runProviderLimit(t, Options(claudeAuth()), header, []byte("slow"), 2)
	if err != nil || calls != 3 || !reflect.DeepEqual(waits, claudeBackoff[:2]) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func assertXAISucceeds(t *testing.T) {
	calls, waits, err := runProviderLimit(t, codex.XAIOptions(), nil, []byte("slow"), 1)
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

func runProviderLimit(t *testing.T, opts codex.Options, header http.Header, body []byte, failures int) (int, []time.Duration, error) {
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
	opts.Decode = func(io.Reader) (codex.Response, error) {
		return codex.Response{Status: "completed"}, nil
	}
	opts.Wait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	_, err := codex.NewClient(claudeAuth(), opts).Complete(context.Background(), codex.Request{})
	return calls, waits, err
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

func assertClaudeExhausted(t *testing.T, err error, until time.Time, calls, wantCalls int, waits []time.Duration) {
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) {
		t.Fatalf("type %T: %v", err, err)
	}
	if !exhausted.Until.Equal(until) {
		t.Fatalf("until %s want %s", exhausted.Until, until)
	}
	if !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatal("exhausted must unwrap to provider unavailable")
	}
	if calls != wantCalls {
		t.Fatalf("calls %d want %d", calls, wantCalls)
	}
	if wantCalls == 1 && len(waits) != 0 {
		t.Fatalf("retried: %v", waits)
	}
}

func exposedClaude(err error) string {
	text := ""
	if err != nil {
		text = err.Error()
	}
	var exhausted *codex.ErrAccountExhausted
	if errors.As(err, &exhausted) {
		text += "\n" + exhausted.Body
	}
	return text
}
