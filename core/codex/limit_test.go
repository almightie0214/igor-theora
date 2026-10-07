package codex

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const resetUnix = 1700000000

var backoff = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}

func TestCodexUsageLimitIsExhausted(t *testing.T) {
	t.Run("usage_limit_reached", assertUsageLimitReached)
	t.Run("body wins over header", assertUsageLimitBodyWins)
	t.Run("usage_not_included", assertUsageNotIncluded)
	t.Run("other type retries", assertOtherCodexTypeRetries)
}

func assertUsageLimitReached(t *testing.T) {
	var logs bytes.Buffer
	header := http.Header{}
	header.Set("Retry-After", "30")
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1700000000,"message":"test-id","access_token":"test-access","refresh_token":"test-refresh","code":"secret-code"}}`)
	opts := CodexOptions(testAuth())
	opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	calls, waits, err := runLimit(t, opts, http.StatusTooManyRequests, header, body, 3)
	assertExhausted(t, err, time.Unix(resetUnix, 0).UTC(), calls, 1, waits)
	assertNoSecrets(t, err)
	if !strings.Contains(logs.String(), "provider rate limit") || strings.Contains(logs.String(), "test-access") {
		t.Fatal(logs.String())
	}
}

func assertUsageLimitBodyWins(t *testing.T) {
	header := http.Header{}
	header.Set("X-Codex-Primary-Reset-At", "1600000000")
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1700000000}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	assertExhausted(t, err, time.Unix(resetUnix, 0).UTC(), calls, 1, waits)
}

func assertUsageNotIncluded(t *testing.T) {
	header := http.Header{}
	header.Set("Retry-After", "30")
	body := []byte(`{"error":{"type":"usage_not_included","message":"test-id","access_token":"test-access","refresh_token":"test-refresh","code":"secret-code"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Status != http.StatusTooManyRequests {
		t.Fatalf("rejected: %v", err)
	}
	var exhausted *ErrAccountExhausted
	if errors.As(err, &exhausted) || errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("not included must stay rejected: %v", err)
	}
	if calls != 1 || len(waits) != 0 {
		t.Fatalf("calls %d waits %v", calls, waits)
	}
	assertNoSecrets(t, err)
}

func assertOtherCodexTypeRetries(t *testing.T) {
	header := http.Header{}
	header.Set("Retry-After", "7")
	body := []byte(`{"error":{"type":"rate_limit_exceeded"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 1)
	if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{7 * time.Second}) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func TestRateLimitRetryLimitIsExhausted(t *testing.T) {
	t.Run("429", assertSixRateLimitsExhausted)
	t.Run("unrecognized", assertUnrecognizedStillExhausted)
	t.Run("503", func(t *testing.T) { assertUnavailableStatus(t, http.StatusServiceUnavailable) })
	t.Run("408", func(t *testing.T) { assertUnavailableStatus(t, http.StatusRequestTimeout) })
	t.Run("connection", assertConnectionStaysUnavailable)
}

func assertSixRateLimitsExhausted(t *testing.T) {
	body := []byte(`{"message":"slow test-access test-id"}`)
	calls, waits, err := runLimit(t, Options{}, http.StatusTooManyRequests, nil, body, 6)
	assertExhausted(t, err, time.Time{}, calls, 6, waits)
	assertBackoff(t, waits)
	assertNoSecrets(t, err)
}

func assertUnrecognizedStillExhausted(t *testing.T) {
	body := []byte(`{"error":{"type":"rate_limit_exceeded","message":"test-access"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 6)
	assertExhausted(t, err, time.Time{}, calls, 6, waits)
	assertBackoff(t, waits)
	assertNoSecrets(t, err)
}

func assertUnavailableStatus(t *testing.T, status int) {
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1700000000}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), status, nil, body, 6)
	var exhausted *ErrAccountExhausted
	if errors.As(err, &exhausted) || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("status %d: %v", status, err)
	}
	if calls != 6 {
		t.Fatalf("calls %d", calls)
	}
	assertBackoff(t, waits)
	if !strings.Contains(err.Error(), "model request retry limit") {
		t.Fatalf("status %d changed retry limit: %v", status, err)
	}
}

func assertConnectionStaysUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	var waits []time.Duration
	_, err := NewClient(testAuth(), Options{URL: url, Wait: func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}}).Complete(context.Background(), Request{})
	var exhausted *ErrAccountExhausted
	if errors.As(err, &exhausted) || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal(err)
	}
	assertBackoff(t, waits)
}

func TestLimitInvalidResetAndBody(t *testing.T) {
	t.Run("invalid json", assertInvalidJSONRetries)
	t.Run("invalid reset uses header", assertInvalidResetUsesHeader)
	t.Run("negative reset uses header", assertNegativeResetUsesHeader)
	t.Run("invalid reset missing header", assertInvalidResetZero)
	t.Run("missing reset missing header", assertMissingResetZero)
	t.Run("null reset missing header", assertNullResetZero)
	t.Run("invalid header", assertInvalidHeaderZero)
	t.Run("64KiB", assertLimitBodyCap)
	t.Run("hook sees 64KiB", assertHookBodyCap)
}

func assertInvalidJSONRetries(t *testing.T) {
	body := []byte(`{"error": not-json, "access_token":"test-access"}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 1)
	if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func assertInvalidResetUsesHeader(t *testing.T) {
	header := http.Header{}
	header.Set("X-Codex-Primary-Reset-At", "1700000000")
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":"bad","message":"test-id","access_token":"test-access"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	assertExhausted(t, err, time.Unix(resetUnix, 0).UTC(), calls, 1, waits)
	assertNoSecrets(t, err)
}

func assertNegativeResetUsesHeader(t *testing.T) {
	header := http.Header{}
	header.Set("X-Codex-Primary-Reset-At", "1700000000")
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":-1}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	assertExhausted(t, err, time.Unix(resetUnix, 0).UTC(), calls, 1, waits)
}

func assertInvalidResetZero(t *testing.T) {
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":"bad","message":"test-id","access_token":"test-access"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 3)
	assertExhausted(t, err, time.Time{}, calls, 1, waits)
	assertNoSecrets(t, err)
}

func assertMissingResetZero(t *testing.T) {
	body := []byte(`{"error":{"type":"usage_limit_reached","message":"test-id","access_token":"test-access"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 3)
	assertExhausted(t, err, time.Time{}, calls, 1, waits)
	assertNoSecrets(t, err)
}

func assertNullResetZero(t *testing.T) {
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":null,"access_token":"test-access"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 3)
	assertExhausted(t, err, time.Time{}, calls, 1, waits)
	assertNoSecrets(t, err)
}

func assertInvalidHeaderZero(t *testing.T) {
	header := http.Header{}
	header.Set("X-Codex-Primary-Reset-At", "soon")
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1.5,"message":"test-id","access_token":"test-access"}}`)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	assertExhausted(t, err, time.Time{}, calls, 1, waits)
	assertNoSecrets(t, err)
}

func assertLimitBodyCap(t *testing.T) {
	exact := sizedUsageLimit(t, limitBodyCap)
	calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, exact, 1)
	assertExhausted(t, err, time.Time{}, calls, 1, waits)
	assertNoSecrets(t, err)
	extra := append(append([]byte{}, exact...), []byte("PAST-LIMIT-SECRET")...)
	calls, waits, err = runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, extra, 1)
	assertExhausted(t, err, time.Time{}, calls, 1, waits)
	if strings.Contains(err.Error(), "PAST-LIMIT-SECRET") || strings.Contains(exposedText(err), "test-access") || strings.Contains(exposedText(err), "secret-code") {
		t.Fatal("body past 64KiB or secret leaked")
	}
}

func assertHookBodyCap(t *testing.T) {
	for _, extra := range []int{0, 1} {
		got := -1
		body := append(sizedUsageLimit(t, limitBodyCap), bytes.Repeat([]byte("Z"), extra)...)
		opts := Options{Limit: func(_ http.Header, raw []byte) error {
			got = len(raw)
			return &ErrAccountExhausted{}
		}}
		calls, _, err := runLimit(t, opts, http.StatusTooManyRequests, nil, body, 1)
		var exhausted *ErrAccountExhausted
		if calls != 1 || got != limitBodyCap || !errors.As(err, &exhausted) || !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("extra %d calls %d len %d err %v", extra, calls, got, err)
		}
	}
}

func sizedUsageLimit(t *testing.T, n int) []byte {
	prefix := []byte(`{"error":{"type":"usage_limit_reached","resets_at":"bad","access_token":"test-access","refresh_token":"test-refresh","code":"secret-code","pad":"`)
	suffix := []byte(`"}}`)
	pad := n - len(prefix) - len(suffix)
	if pad < 0 {
		t.Fatalf("size %d smaller than prefix", n)
	}
	out := make([]byte, 0, n)
	out = append(out, prefix...)
	out = append(out, bytes.Repeat([]byte("q"), pad)...)
	out = append(out, suffix...)
	if len(out) != n {
		t.Fatalf("len %d want %d", len(out), n)
	}
	return out
}

func runLimit(t *testing.T, opts Options, status int, header http.Header, body []byte, failures int) (int, []time.Duration, error) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls <= failures {
			writeLimit(w, header, status, body)
			return
		}
		respondText(t, w)
	}))
	defer server.Close()
	var waits []time.Duration
	opts.URL = server.URL
	opts.Wait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	_, err := NewClient(testAuth(), opts).Complete(context.Background(), Request{})
	return calls, waits, err
}

func writeLimit(w http.ResponseWriter, header http.Header, status int, body []byte) {
	for key, values := range header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(status)
	w.Write(body)
}

func assertExhausted(t *testing.T, err error, until time.Time, calls, wantCalls int, waits []time.Duration) {
	var exhausted *ErrAccountExhausted
	if !errors.As(err, &exhausted) {
		t.Fatalf("type %T: %v", err, err)
	}
	if !exhausted.Until.Equal(until) {
		t.Fatalf("until %s want %s", exhausted.Until, until)
	}
	if !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal("exhausted must unwrap to provider unavailable")
	}
	if calls != wantCalls {
		t.Fatalf("calls %d want %d", calls, wantCalls)
	}
	if wantCalls == 1 && len(waits) != 0 {
		t.Fatalf("retried: %v", waits)
	}
}

func assertBackoff(t *testing.T, waits []time.Duration) {
	if !reflect.DeepEqual(waits, backoff) {
		t.Fatalf("waits %v", waits)
	}
}

func assertNoSecrets(t *testing.T, err error) {
	text := exposedText(err)
	for _, secret := range []string{"test-access", "test-refresh", "test-id", "secret-code"} {
		if strings.Contains(text, secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
	if !strings.Contains(text, "[redacted]") {
		t.Fatal("secret removal path not used")
	}
}

func exposedText(err error) string {
	text := err.Error()
	var exhausted *ErrAccountExhausted
	if errors.As(err, &exhausted) {
		text += "\n" + exhausted.Body
	}
	var rejected *ErrProviderRejected
	if errors.As(err, &rejected) {
		text += "\n" + rejected.Body
	}
	return text
}
