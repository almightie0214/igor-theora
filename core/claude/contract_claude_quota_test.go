//theora:reads core/claude/testdata/**

package claude

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestClaudeQuota(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ClaudeQuotaDecodesLimits", checkClaudeQuotaDecodesLimits},
		{"ClaudeQuotaValues", checkClaudeQuotaValues},
		{"ClaudeUnknownWindowIsModelScoped", checkClaudeUnknownWindowIsModelScoped},
		{"ClaudeRejectedHeadersMergeQuota", checkClaudeRejectedHeadersMergeQuota},
		{"ClaudeCreditExhausted", checkClaudeCreditExhausted},
		{"SharedFailureCodes", checkClaudeSharedFailureCodes},
		{"ClaudeOrganization", checkClaudeOrganization},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkClaudeOrganization(t *testing.T) {
	for _, key := range []bool{true, false} {
		t.Run(fmt.Sprintf("key=%t", key), func(t *testing.T) {
			auth := claudeAuth()
			if key {
				auth = &codex.Auth{Provider: "claude", APIKey: "test-api-key-0123456789", WorkspaceID: "wrkspc_first"}
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				assertKeyHeaders(t, r, auth)
				if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.URL.RawQuery != "limit=100" {
					t.Errorf("organization request = %s %s", r.Method, r.URL)
				}
				if r.Header.Get("anthropic-workspace-id") != auth.WorkspaceID || r.Header.Get("Accept") != "application/json" {
					t.Error("organization request lost workspace or Accept header")
				}
				w.Header().Set("anthropic-organization-id", "claude-org")
				w.Header().Set("openai-organization", "other-org")
			}))
			defer server.Close()
			opts := Options(auth)
			opts.ModelsURL = server.URL + "/v1/models?limit=100"
			opts.NoRefresh = true
			org, err := codex.NewClient(auth, opts).Organization(t.Context())
			if key {
				if err != nil || org != "claude-org" || calls != 1 {
					t.Fatalf("key organization = %q, calls %d, error %v", org, calls, err)
				}
			} else if err == nil || org != "" || calls != 0 {
				t.Fatalf("OAuth organization = %q, calls %d, error %v", org, calls, err)
			}
		})
	}
}

func checkClaudeQuotaDecodesLimits(t *testing.T) {
	data, err := os.ReadFile("testdata/usage.json")
	if err != nil {
		t.Fatal(err)
	}
	auth := &codex.Auth{Provider: "claude", AccessToken: "test-access", UserAgent: "claude-cli/test", ExpiresAt: time.Now().Add(time.Hour)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "claude-cli/test" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("wrong quota headers")
		}
		w.Write(data)
	}))
	defer srv.Close()
	opts := Options(auth)
	if opts.QuotaURL != "https://api.anthropic.com/api/oauth/usage" {
		t.Fatal(opts.QuotaURL)
	}
	opts.QuotaURL = srv.URL
	q, err := codex.NewClient(auth, opts).Quota(context.Background())
	if err != nil || len(q.Windows) != 3 {
		t.Fatalf("%+v %v", q, err)
	}
	for i, label := range []string{"5h", "1주", "1주 · Fable"} {
		w := q.Windows[i]
		if w.Label != label || w.UsedPercent != []float64{9, 49, 82}[i] || w.Severity != []string{"normal", "normal", "warning"}[i] || w.ResetsAt.IsZero() {
			t.Fatal(w)
		}
	}
}

func checkClaudeQuotaValues(t *testing.T) {
	reset := time.Unix(1794567600, 0).UTC()
	for _, tc := range []struct {
		value string
		want  float64
		valid bool
	}{
		{"1.06", 106, true},
		{"0", 0, true},
		{"-0.01", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{"-Inf", 0, false},
		{"not-a-number", 0, false},
		{"1e307", 0, false},
	} {
		t.Run("header/"+tc.value, func(t *testing.T) {
			h := make(http.Header)
			h.Set(unifiedPrefix+"5h-utilization", tc.value)
			h.Set(unifiedPrefix+"5h-status", "rejected")
			h.Set(unifiedPrefix+"5h-reset", "1794567600")
			q, ok := Options(nil).QuotaFromHeaders(h, "claude-fable-5-2")
			if !tc.valid {
				if ok || len(q.Windows) != 0 {
					t.Fatalf("invalid usage produced quota: %+v", q)
				}
				return
			}
			want := codex.QuotaWindow{Label: "5h", UsedPercent: tc.want, Severity: "rejected", ResetsAt: reset}
			if !ok || len(q.Windows) != 1 || q.Windows[0] != want {
				t.Fatalf("quota = %+v, want %+v", q, want)
			}
		})
	}
	for _, tc := range []struct {
		value       string
		want        float64
		windows     int
		formatError bool
	}{
		{"106", 106, 1, false},
		{"0", 0, 1, false},
		{"-1", 0, 0, false},
		{"NaN", 0, 0, true},
		{"Inf", 0, 0, true},
		{"1e309", 0, 0, true},
		{"\"not-a-number\"", 0, 0, true},
	} {
		t.Run("query/"+tc.value, func(t *testing.T) {
			data := []byte(fmt.Sprintf(`{"limits":[{"kind":"session","percent":%s,"severity":"rejected","resets_at":%q}]}`, tc.value, reset.Format(time.RFC3339)))
			q, err := Options(nil).Quota(data)
			if errors.Is(err, codex.ErrQuotaFormat) != tc.formatError || len(q.Windows) != tc.windows {
				t.Fatalf("quota = %+v, error = %v", q, err)
			}
			if tc.windows != 0 {
				want := codex.QuotaWindow{Label: "5h", UsedPercent: tc.want, Severity: "rejected", ResetsAt: reset}
				if q.Windows[0] != want {
					t.Fatalf("window = %+v, want %+v", q.Windows[0], want)
				}
			}
		})
	}
}

func checkClaudeUnknownWindowIsModelScoped(t *testing.T) {
	h := make(http.Header)
	h.Set("anthropic-ratelimit-unified-7d_xx-utilization", "0.5")
	h.Set("anthropic-ratelimit-unified-7d_xx-reset", "1791374400")
	h.Set("anthropic-ratelimit-unified-7d-utilization", "0.25")
	h.Set("anthropic-ratelimit-unified-utilization", "0.9")
	h.Set("anthropic-ratelimit-unified-7d_oi-surpassed-threshold", "1.0")
	hook := Options(nil).QuotaFromHeaders
	q, ok := hook(h, "claude-opus-5-5")
	if !ok || len(q.Windows) != 2 || q.Windows[0].Label != "1주" || q.Windows[1].Label != "7d_xx · claude-opus-5-5" || q.Windows[1].UsedPercent != 50 || q.Windows[1].ResetsAt.Unix() != 1791374400 {
		t.Fatalf("%+v", q)
	}
	if q, _ := hook(h, ""); len(q.Windows) != 1 || q.Windows[0].Label != "1주" {
		t.Fatalf("unknown window without a model: %+v", q)
	}
}

func checkClaudeRejectedHeadersMergeQuota(t *testing.T) {
	body := []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit. Please try again later. test-access"}}`)
	over := fableRejected()
	over.Set(unifiedPrefix+"5h-utilization", "1.06")
	over.Set(unifiedPrefix+"5h-status", "rejected")
	over.Set(unifiedPrefix+"7d_oi-utilization", "0.72")
	for _, tc := range []struct {
		name   string
		header http.Header
		want   map[string]float64
	}{
		{"full", fableRejected(), map[string]float64{"5h": 9, "1주": 77, "1주 · Fable": 100}},
		{"over", over, map[string]float64{"5h": 106, "1주": 77, "1주 · Fable": 72}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, calls, waits, err := runProviderLimit(t, Options(claudeAuth()), tc.header, body, 3)
			var reached *codex.ErrQuotaReached
			if !errors.As(err, &reached) || !errors.Is(err, codex.ErrProviderUnavailable) || calls != 1 || len(waits) != 0 {
				t.Fatalf("calls %d waits %v err %T %v", calls, waits, err, err)
			}
			if strings.Contains(reached.Body, "test-access") || !strings.Contains(reached.Body, "rate_limit_error") {
				t.Fatal("body not scrubbed", reached.Body)
			}
			for name, q := range map[string]*codex.Quota{"error": &reached.Quota, "response": result.Quota} {
				if q == nil || q.CreditState != "none" || len(q.Windows) != 3 {
					t.Fatalf("%s quota %+v", name, q)
				}
				for _, w := range q.Windows {
					if tc.want[w.Label] != w.UsedPercent || w.ResetsAt.IsZero() {
						t.Fatalf("%s window %+v", name, w)
					}
				}
			}
		})
	}
}

func checkClaudeCreditExhausted(t *testing.T) {
	const secret = "unpatterned-api-key-0123456789"
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"balance", 400, `{"error":{"type":"invalid_request_error","message":"Your credit balance is too low ` + secret + `"}}`},
		{"specified", 400, `{"error":{"type":"invalid_request_error","message":"You have reached your specified spend limit ` + secret + `"}}`},
		{"tier", 429, `{"error":{"type":"rate_limit_error","details":{"error_code":"enforced_spend_limit_reached"},"message":"` + secret + `"}}`},
	}
	for _, key := range []bool{true, false} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%s/key=%t", tc.name, key), func(t *testing.T) {
				auth := claudeAuth()
				auth.AccessToken = secret
				if key {
					auth = &codex.Auth{Provider: "claude", APIKey: secret}
				}
				calls, waits := 0, 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.body)
				}))
				defer server.Close()
				opts := Options(auth)
				opts.URL = server.URL
				opts.Wait = func(context.Context, time.Duration) error { waits++; return nil }
				_, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Model: "claude-test"})
				var exhausted *codex.ErrCreditExhausted
				if !errors.As(err, &exhausted) || !errors.Is(err, codex.ErrProviderUnavailable) || exhausted.Status != tc.status {
					t.Fatalf("credit exhaustion: %v", err)
				}
				if calls != 1 || waits != 0 || strings.Contains(exhausted.Body, secret) || !strings.Contains(exhausted.Body, "[redacted]") {
					t.Fatalf("calls %d waits %d body %s", calls, waits, exhausted.Body)
				}
			})
		}
	}
	t.Run("ordinary rate limit", assertKeyRateLimit)
	t.Run("other bad requests", assertKeyBadRequests)
}

func checkClaudeSharedFailureCodes(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{
		{"usage_limit_reached", &codex.ErrQuotaReached{}},
		{"insufficient_quota", &codex.ErrCreditExhausted{}},
		{"credit_balance_exhausted", &codex.ErrCreditExhausted{}},
		{"organization_spend_limit_exceeded", &codex.ErrCreditExhausted{}},
		{"project_spend_limit_exceeded", &codex.ErrCreditExhausted{}},
		{"organization_usage_limit_exceeded", &codex.ErrCreditExhausted{}},
		{"insufficient_credits", &codex.ErrCreditExhausted{}},
		{"enforced_spend_limit_reached", &codex.ErrCreditExhausted{}},
		{"usage_not_included", &codex.ErrProviderRejected{}},
		{"context_length_exceeded", codex.ErrContextOverflow},
	} {
		t.Run(tc.code, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"error":{"details":{"error_code":%q},"message":"diagnostic test-access"}}`, tc.code))
			_, calls, waits, err := runProviderLimit(t, Options(claudeAuth()), nil, body, 1)
			streamErr := codex.FailedResponseError(codex.Response{Status: "failed", ErrorCode: tc.code, Error: "diagnostic"})
			if calls != 1 || len(waits) != 0 {
				t.Fatalf("calls=%d waits=%v", calls, waits)
			}
			for _, got := range []error{err, streamErr} {
				matches := reflect.TypeOf(got) == reflect.TypeOf(tc.want)
				if tc.want == codex.ErrContextOverflow {
					matches = errors.Is(got, tc.want)
				}
				if !matches {
					t.Fatalf("error=%T %v; want %T", got, got, tc.want)
				}
			}
			if !strings.Contains(err.Error(), "diagnostic") || strings.Contains(err.Error(), "test-access") {
				t.Fatalf("unsafe or missing HTTP diagnostic: %v", err)
			}
		})
	}
}

func assertKeyBadRequests(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"bad input"}}`,
		`{"message":"You have reached your specified limit"}`,
		`{"error":{"message":"Not a prefix: You have reached your specified limit"}}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(400)
			fmt.Fprint(w, body)
		}))
		auth := &codex.Auth{Provider: "claude", APIKey: "test-api-key-0123456789"}
		opts := Options(auth)
		opts.URL = server.URL
		_, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Model: "claude-test"})
		server.Close()
		var rejected *codex.ErrRequestRejected
		if !errors.As(err, &rejected) || rejected.Status != 400 {
			t.Fatalf("other bad request: %v", err)
		}
	}
}

func assertKeyRateLimit(t *testing.T) {
	calls, waits := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(429)
		fmt.Fprint(w, `{"error":{"type":"rate_limit_error","message":"slow down"}}`)
	}))
	defer server.Close()
	auth := &codex.Auth{Provider: "claude", APIKey: "test-api-key-0123456789"}
	opts := Options(auth)
	opts.URL = server.URL
	opts.Wait = func(_ context.Context, d time.Duration) error {
		waits++
		if d != 0 {
			t.Errorf("wait %s; want Retry-After 0", d)
		}
		return nil
	}
	_, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Model: "claude-test"})
	var exhausted *codex.ErrCreditExhausted
	if !errors.Is(err, codex.ErrProviderUnavailable) || errors.As(err, &exhausted) || calls != 6 || waits != 5 {
		t.Fatalf("calls %d waits %d err %v", calls, waits, err)
	}
}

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
