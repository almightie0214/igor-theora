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

var backoff = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}

func TestCodexUsageLimitIsQuotaReached(t *testing.T) {
	t.Run("usage_limit_reached", assertUsageLimitReached)
	t.Run("headers kept", assertUsageLimitKeepsHeaders)
	t.Run("usage_not_included", assertUsageNotIncluded)
	t.Run("other type retries", assertOtherCodexTypeRetries)
	t.Run("invalid json retries", assertInvalidJSONRetries)
}

func assertUsageLimitReached(t *testing.T) {
	var logs bytes.Buffer
	header := http.Header{}
	header.Set("Retry-After", "30")
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1700000000,"message":"test-id","access_token":"test-access","refresh_token":"test-refresh","code":"secret-code"}}`)
	opts := CodexOptions(testAuth())
	opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	_, calls, waits, err := runLimit(t, opts, http.StatusTooManyRequests, header, body, 3)
	reached := assertQuotaReached(t, err, calls, waits)
	if len(reached.Quota.Windows) != 0 {
		t.Fatalf("body-only limit invented windows: %+v", reached.Quota)
	}
	assertNoSecrets(t, err)
	if !strings.Contains(logs.String(), "provider rate limit") || strings.Contains(logs.String(), "test-access") {
		t.Fatal(logs.String())
	}
}

func assertUsageLimitKeepsHeaders(t *testing.T) {
	header := quotaHeader("primary", "50", "300")
	body := []byte(`{"error":{"type":"usage_limit_reached"}}`)
	result, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	reached := assertQuotaReached(t, err, calls, waits)
	if len(reached.Quota.Windows) != 1 || reached.Quota.Windows[0].UsedPercent != 50 || result.Quota == nil || len(result.Quota.Windows) != 1 {
		t.Fatalf("429 windows lost: %+v %+v", reached.Quota, result.Quota)
	}
}

func assertUsageNotIncluded(t *testing.T) {
	header := http.Header{}
	header.Set("Retry-After", "30")
	body := []byte(`{"error":{"type":"usage_not_included","message":"test-id","access_token":"test-access","refresh_token":"test-refresh","code":"secret-code"}}`)
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Status != http.StatusTooManyRequests {
		t.Fatalf("rejected: %v", err)
	}
	var reached *ErrQuotaReached
	if errors.As(err, &reached) || errors.Is(err, ErrProviderUnavailable) {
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
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 1)
	if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{7 * time.Second}) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func assertInvalidJSONRetries(t *testing.T) {
	body := []byte(`{"error": not-json, "access_token":"test-access"}`)
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 1)
	if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
}

func TestPlain429KeepsBackoff(t *testing.T) {
	t.Run("429", assertSixRateLimitsUnavailable)
	t.Run("window below 100", assertBelowFullUnavailable)
	t.Run("503", func(t *testing.T) { assertUnavailableStatus(t, http.StatusServiceUnavailable) })
	t.Run("408", func(t *testing.T) { assertUnavailableStatus(t, http.StatusRequestTimeout) })
	t.Run("connection", assertConnectionStaysUnavailable)
	t.Run("full window stops", assertFullWindowStops)
}

func assertSixRateLimitsUnavailable(t *testing.T) {
	body := []byte(`{"message":"slow test-access test-id"}`)
	_, calls, waits, err := runLimit(t, Options{}, http.StatusTooManyRequests, nil, body, 6)
	assertRetryLimit(t, err, calls, waits)
}

func assertBelowFullUnavailable(t *testing.T) {
	body := []byte(`{"error":{"type":"rate_limit_exceeded","message":"test-access"}}`)
	result, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, quotaHeader("primary", "99.5", "300"), body, 6)
	assertRetryLimit(t, err, calls, waits)
	if strings.Contains(err.Error(), "test-access") {
		t.Fatal("leaked token")
	}
	if result.Quota == nil || len(result.Quota.Windows) != 1 || result.Quota.Windows[0].UsedPercent != 99.5 {
		t.Fatalf("retry limit dropped 429 headers: %+v", result.Quota)
	}
}

func assertRetryLimit(t *testing.T, err error, calls int, waits []time.Duration) {
	var reached *ErrQuotaReached
	var exhausted *ErrAccountExhausted
	if errors.As(err, &reached) || errors.As(err, &exhausted) || !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "model request retry limit") {
		t.Fatalf("type %T: %v", err, err)
	}
	if calls != 6 {
		t.Fatalf("calls %d", calls)
	}
	assertBackoff(t, waits)
}

func assertUnavailableStatus(t *testing.T, status int) {
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1700000000}}`)
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), status, quotaHeader("primary", "100", "300"), body, 6)
	assertRetryLimit(t, err, calls, waits)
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
	var reached *ErrQuotaReached
	if errors.As(err, &reached) || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal(err)
	}
	assertBackoff(t, waits)
}

func assertFullWindowStops(t *testing.T) {
	for _, opts := range []Options{CodexOptions(testAuth()), XAIOptions()} {
		header := quotaHeader("secondary", "100", "10080")
		header.Set("x-ratelimit-limit-tokens", "100")
		header.Set("x-ratelimit-remaining-tokens", "0")
		_, calls, waits, err := runLimit(t, opts, http.StatusTooManyRequests, header, []byte(`{"error":{"type":"other"}}`), 3)
		reached := assertQuotaReached(t, err, calls, waits)
		if len(reached.Quota.Windows) != 1 || reached.Quota.Windows[0].UsedPercent != 100 {
			t.Fatalf("%+v", reached.Quota)
		}
	}
}

func TestLimitBodyCap(t *testing.T) {
	exact := sizedUsageLimit(t, limitBodyCap)
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, exact, 1)
	assertQuotaReached(t, err, calls, waits)
	assertNoSecrets(t, err)
	extra := append(append([]byte{}, exact...), []byte("PAST-LIMIT-SECRET")...)
	_, calls, waits, err = runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, extra, 1)
	assertQuotaReached(t, err, calls, waits)
	if strings.Contains(err.Error(), "PAST-LIMIT-SECRET") || strings.Contains(exposedText(err), "test-access") || strings.Contains(exposedText(err), "secret-code") {
		t.Fatal("body past 64KiB or secret leaked")
	}
	for _, more := range []int{0, 1} {
		got := -1
		body := append(sizedUsageLimit(t, limitBodyCap), bytes.Repeat([]byte("Z"), more)...)
		opts := Options{Limit: func(_ http.Header, raw []byte) error {
			got = len(raw)
			return &ErrQuotaReached{}
		}}
		_, calls, _, err := runLimit(t, opts, http.StatusTooManyRequests, nil, body, 1)
		var reached *ErrQuotaReached
		if calls != 1 || got != limitBodyCap || !errors.As(err, &reached) || !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("extra %d calls %d len %d err %v", more, calls, got, err)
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

func quotaHeader(name, used, minutes string) http.Header {
	h := http.Header{}
	h.Set("x-codex-"+name+"-used-percent", used)
	h.Set("x-codex-"+name+"-window-minutes", minutes)
	h.Set("x-codex-"+name+"-reset-at", "1791374400")
	return h
}

func runLimit(t *testing.T, opts Options, status int, header http.Header, body []byte, failures int) (Response, int, []time.Duration, error) {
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
	result, err := NewClient(testAuth(), opts).Complete(context.Background(), Request{})
	return result, calls, waits, err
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

func assertQuotaReached(t *testing.T, err error, calls int, waits []time.Duration) *ErrQuotaReached {
	var reached *ErrQuotaReached
	if !errors.As(err, &reached) {
		t.Fatalf("type %T: %v", err, err)
	}
	if !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal("quota reached must unwrap to provider unavailable")
	}
	if calls != 1 || len(waits) != 0 {
		t.Fatalf("calls %d waits %v", calls, waits)
	}
	return reached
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
	var reached *ErrQuotaReached
	if errors.As(err, &reached) {
		text += "\n" + reached.Body
	}
	var rejected *ErrProviderRejected
	if errors.As(err, &rejected) {
		text += "\n" + rejected.Body
	}
	return text
}
