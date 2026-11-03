package codex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

func TestProviderQuota(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"OptionsQuota", checkOptionsQuota},
		{"CodexQuotaDecodesWhamUsage", checkCodexQuotaDecodesWhamUsage},
		{"XAIQuotaDecodesBilling", checkXAIQuotaDecodesBilling},
		{"CoralBalance", checkCoralBalance},
		{"CoralCreditLimit", checkCoralCreditLimit},
		{"CodexKeyCreditLimit", checkCodexKeyCreditLimit},
		{"KeyCreditLimit", checkKeyCreditLimit},
		{"HivePortalBalance", checkHivePortalBalance},
		{"HivePortalCookieUpdates", checkHivePortalCookieUpdates},
		{"HivePortalRejection", checkHivePortalRejection},
		{"HivePortalOrg", checkHivePortalOrg},
		{"ClaudeConsoleBalance", checkClaudeConsoleBalance},
		{"ClaudeConsoleRejection", checkClaudeConsoleRejection},
		{"ClaudeKeyOrganization", checkClaudeKeyOrganization},
		{"CodexKeyOrganization", checkCodexKeyOrganization},
		{"CodexPortalBalance", checkCodexPortalBalance},
		{"CodexPortalRejection", checkCodexPortalRejection},
		{"CodexPortalCredentials", checkCodexPortalCredentials},
		{"PortalRequestFailures", checkPortalRequestFailures},
		{"CodexUsageLimitIsQuotaReached", checkCodexUsageLimitIsQuotaReached},
		{"Plain429KeepsBackoff", checkPlain429KeepsBackoff},
		{"CompleteAttachesQuotaOnSuccessOnly", checkCompleteAttachesQuotaOnSuccessOnly},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCodexQuotaDecodesWhamUsage(t *testing.T) {
	data, err := os.ReadFile("testdata/wham.json")
	if err != nil {
		t.Fatal(err)
	}
	a := quotaAuth(t, "codex")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("ChatGPT-Account-ID") != "test-account" || r.Header.Get("User-Agent") != "codex_cli_rs" || r.Header.Get("Originator") != "codex_cli_rs" {
			t.Error("missing quota headers")
		}
		w.Write(data)
	}))
	defer srv.Close()
	opts := CodexOptions(a)
	if opts.QuotaURL != "https://chatgpt.com/backend-api/wham/usage" {
		t.Fatal(opts.QuotaURL)
	}
	opts.QuotaURL = srv.URL
	q, err := NewClient(a, opts).Quota(context.Background())
	if err != nil || q.Plan != "pro" || q.Credits != "123.4500" || len(q.Windows) != 1 || q.CreditState != "usable" {
		t.Fatalf("%+v %v", q, err)
	}
	if q.Windows[0].Label != "1주" || q.Windows[0].UsedPercent != 88 || q.Windows[0].ResetsAt.Unix() != 1791374400 {
		t.Fatal(q)
	}
	for _, used := range []string{"-1", "101"} {
		q, err := codexQuota([]byte(strings.Replace(string(data), "88", used, 1)))
		if err != nil || len(q.Windows) != 0 {
			t.Fatalf("invalid percentage: %+v %v", q, err)
		}
	}
}

func checkXAIQuotaDecodesBilling(t *testing.T) {
	data, err := os.ReadFile("testdata/billing.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	opts := XAIOptions()
	if opts.QuotaURL != "https://cli-chat-proxy.grok.com/v1/billing?format=credits" {
		t.Fatal(opts.QuotaURL)
	}
	opts.QuotaURL = srv.URL
	q, err := NewClient(quotaAuth(t, "xai"), opts).Quota(context.Background())
	if err != nil || len(q.Windows) != 1 {
		t.Fatalf("%+v %v", q, err)
	}
	w := q.Windows[0]
	if w.Label != "1주" || w.UsedPercent != 1 || w.ResetsAt.Format(time.RFC3339) != "2026-10-08T12:00:00Z" || q.Plan != "" || q.Credits != "" || q.CreditState != "none" {
		t.Fatal(q)
	}
	for _, bad := range []string{`{}`, `null`, `{"config":{}}`, `{"config":{"creditUsagePercent":"1"}}`, `[]`} {
		if _, err := xaiQuota([]byte(bad)); !errors.Is(err, ErrQuotaFormat) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}

func checkCoralBalance(t *testing.T) {
	for _, tc := range []struct {
		body, credits, state string
		invalid              bool
	}{
		{`{"currency":"USD","balance":34.14}`, "$34.14", "usable", false},
		{`{"currency":"USD","balance":0}`, "$0.00", "none", false},
		{`{"balance":-1.2}`, "$-1.20", "none", false},
		{`{}`, "", "", true},
		{`{"balance":"34.14"}`, "", "", true},
		{`{"balance":null}`, "", "", true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v1/quota" || r.Header.Get("Authorization") != "Bearer "+coralAuth().APIKey {
					t.Error("wrong quota request")
				}
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			opts := CoralOptions()
			if opts.QuotaURL != "https://inference.coralbricks.ai/v1/quota" {
				t.Fatal(opts.QuotaURL)
			}
			opts.QuotaURL = server.URL + "/v1/quota"
			q, err := NewClient(coralAuth(), opts).Quota(context.Background())
			if tc.invalid {
				if !errors.Is(err, ErrQuotaFormat) {
					t.Fatal(err)
				}
				return
			}
			if err != nil || q.Credits != tc.credits || q.CreditState != tc.state || len(q.Windows) != 0 {
				t.Fatalf("%+v %v", q, err)
			}
		})
	}
}

func checkCoralCreditLimit(t *testing.T) {
	for _, code := range []string{"insufficient_credits", "concurrency_limit", "rate_limit_exceeded"} {
		t.Run(code, func(t *testing.T) {
			body := []byte(`{"error":{"code":"` + code + `"}}`)
			_, calls, waits, err := runLimit(t, CoralOptions(), 429, http.Header{"Retry-After": {"2"}}, body, 1)
			if code == "insufficient_credits" {
				var exhausted *ErrCreditExhausted
				if !errors.As(err, &exhausted) || exhausted.Status != 429 || calls != 1 || len(waits) != 0 {
					t.Fatalf("calls=%d waits=%v err=%v", calls, waits, err)
				}
			} else if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
				t.Fatalf("calls=%d waits=%v err=%v", calls, waits, err)
			}
		})
	}
}

func checkCodexKeyCreditLimit(t *testing.T) {
	auth := codexKeyAuth()
	opts := CodexOptions(auth)
	if opts.QuotaURL != "" {
		t.Fatal("key preset has a quota endpoint")
	}
	if _, err := NewClient(auth, opts).Quota(context.Background()); !errors.Is(err, ErrQuotaUnsupported) {
		t.Fatalf("key quota: %v", err)
	}
	for _, tc := range []struct {
		name, body string
		exhausted  bool
	}{
		{"balance", `{"error":{"code":"credit_balance_exhausted"}}`, true},
		{"organization spend", `{"error":{"code":"organization_spend_limit_exceeded"}}`, true},
		{"project spend", `{"error":{"code":"project_spend_limit_exceeded"}}`, true},
		{"organization usage", `{"error":{"code":"organization_usage_limit_exceeded"}}`, true},
		{"quota type", `{"error":{"type":"insufficient_quota"}}`, true},
		{"rate limit", `{"error":{"code":"rate_limit_exceeded"}}`, false},
		{"code outside error", `{"error":{"message":"credit_balance_exhausted"},"code":"credit_balance_exhausted"}`, false},
		{"invalid JSON", `{"error":{"type":"insufficient_quota"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			auth := codexKeyAuth()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				for name, values := range codexHeaders() {
					w.Header()[name] = values
				}
				if calls == 1 {
					w.Header().Set("Retry-After", "2")
					w.WriteHeader(429)
					fmt.Fprint(w, strings.Replace(tc.body, `"error":{`, `"error":{"message":"`+auth.APIKey+`",`, 1))
					return
				}
				fmt.Fprint(w, "event: response.completed\ndata: {\"response\":{}}\n\n")
			}))
			defer server.Close()
			opts := CodexOptions(auth)
			opts.URL = server.URL
			var waits []time.Duration
			opts.Wait = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
			client := NewClient(auth, opts)
			result, err := client.Complete(context.Background(), Request{Model: "m"})
			if result.Quota != nil {
				t.Fatal("key request interpreted Codex quota headers")
			}
			if tc.exhausted {
				var exhausted *ErrCreditExhausted
				if !errors.As(err, &exhausted) || exhausted.Status != 429 || calls != 1 || len(waits) != 0 {
					t.Fatalf("calls=%d waits=%v err=%v", calls, waits, err)
				}
				if strings.Contains(err.Error(), auth.APIKey) || !strings.Contains(exhausted.Body, "[redacted]") {
					t.Fatal("credit error did not redact the API key")
				}
			} else if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
				t.Fatalf("calls=%d waits=%v err=%v", calls, waits, err)
			}
		})
	}
}

func checkKeyCreditLimit(t *testing.T) {
	for _, tc := range []struct {
		provider, retryAfter, outcome string
		status                        int
	}{
		{"hive", "2", "exhausted", 405},
		{"hive", "2", "retry", 429},
		{"tokenharbor", "", "exhausted", 400},
		{"tokenharbor", "", "exhausted", 402},
		{"tokenharbor", "", "exhausted", 413},
		{"tokenharbor", "", "rejected", 401},
		{"tokenharbor", "", "rejected", 403},
		{"tokenharbor", "", "exhausted", 429},
		{"tokenharbor", "2", "retry", 429},
		{"tokenharbor", "", "retry", 408},
		{"tokenharbor", "", "retry", 503},
	} {
		t.Run(fmt.Sprintf("%s/%d/retry-after=%s", tc.provider, tc.status, tc.retryAfter), func(t *testing.T) {
			calls := 0
			auth := &Auth{Provider: tc.provider, APIKey: "fixture-api-key-1234"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					if tc.retryAfter != "" {
						w.Header().Set("Retry-After", tc.retryAfter)
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, `{"message":"denied `+auth.APIKey+`"}`)
					return
				}
				if tc.provider == "hive" {
					fmt.Fprint(w, completionOKStream)
				} else {
					respondText(t, w)
				}
			}))
			defer server.Close()
			opts := HiveOptions()
			if tc.provider == "tokenharbor" {
				opts = TokenHarborOptions()
			}
			opts.URL = server.URL
			var waits []time.Duration
			opts.Wait = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
			result, err := NewClient(auth, opts).Complete(context.Background(), Request{Model: "m"})
			if tc.outcome == "retry" {
				if err != nil || result.Status != "completed" || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
					t.Fatalf("result=%+v calls=%d waits=%v err=%v", result, calls, waits, err)
				}
				return
			}
			if calls != 1 || len(waits) != 0 {
				t.Fatalf("calls=%d waits=%v", calls, waits)
			}
			if tc.outcome == "rejected" {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != tc.status || errors.Is(err, ErrProviderUnavailable) || strings.Contains(rejected.Body, auth.APIKey) {
					t.Fatalf("credential rejection not safely classified: %v", err)
				}
				return
			}
			var exhausted *ErrCreditExhausted
			if !errors.As(err, &exhausted) || exhausted.Status != tc.status || !errors.Is(err, ErrProviderUnavailable) ||
				strings.Contains(exhausted.Body, auth.APIKey) || !strings.Contains(exhausted.Body, "[redacted]") {
				t.Fatalf("credit exhaustion not safely classified: %v", err)
			}
		})
	}
}

func checkHivePortalBalance(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		body, credits, state string
		invalid              bool
	}{
		{`{"data":{"billing_info":{"balance":"12.345","recurring":false}}}`, "$12.35", "usable", false},
		{`{"data":{"billing_info":{"balance":"0"}}}`, "$0.00", "none", false},
		{`{"data":{}}`, "", "", true},
		{`{"data":{"billing_info":{}}}`, "", "", true},
		{`{"data":{"billing_info":{"balance":"12.3.4"}}}`, "", "", true},
		{`{"data":{"billing_info":{"balance":"NaN"}}}`, "", "", true},
		{`{"data":{"billing_info":{"balance":"Infinity"}}}`, "", "", true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			server, calls := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/organization/77/balance" {
					t.Errorf("wrong portal request %s %s", r.Method, r.URL.Path)
				}
				w.Write([]byte(tc.body))
			})
			portal := &Portal{Org: "77", SessionKey: "unused-session-key", Cookies: []PortalCookie{
				{Name: "hive-portal-production", Value: "test-cookie", Path: "/"},
				{Name: "expired", Value: "old", Path: "/", Expires: now.Add(-time.Minute)},
				{Name: "elsewhere", Value: "other", Path: "/api/v3"},
			}}
			q, err := portal.HiveBalance(context.Background(), server.Client(), server.URL, now)
			if tc.invalid {
				if !errors.Is(err, ErrQuotaFormat) {
					t.Fatalf("%+v %v", q, err)
				}
			} else if err != nil || q.Credits != tc.credits || q.CreditState != tc.state || len(q.Windows) != 0 {
				t.Fatalf("%+v %v", q, err)
			}
			call := (*calls)[0]
			if call.Cookie != "hive-portal-production=test-cookie" || call.Authorization != "" || call.Organization != "" || call.Accept != "application/json" {
				t.Fatalf("%+v", call)
			}
		})
	}
}

func checkHivePortalCookieUpdates(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	server, _ := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "hive-portal-production=fresh; HttpOnly; SameSite=None; Secure; Path=/; Max-Age=604800")
		w.Header().Add("Set-Cookie", "gone=; Path=/; Max-Age=0")
		w.Header().Add("Set-Cookie", "plain-session=simple")
		w.Write([]byte(`{"data":{"billing_info":{"balance":"1"}}}`))
	})
	portal := &Portal{Org: "77", Cookies: []PortalCookie{
		{Name: "hive-portal-production", Value: "test-cookie", Path: "/", Expires: now.Add(time.Hour)},
		{Name: "gone", Value: "removed"},
	}}
	if _, err := portal.HiveBalance(context.Background(), server.Client(), server.URL, now); err != nil {
		t.Fatal(err)
	}
	byName := map[string]PortalCookie{}
	for _, c := range portal.Cookies {
		byName[c.Name] = c
	}
	if len(portal.Cookies) != 2 {
		t.Fatalf("%+v", portal.Cookies)
	}
	live := byName["hive-portal-production"]
	if live.Value != "fresh" || live.Path != "/" || !live.Expires.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("%+v", live)
	}
	if _, ok := byName["gone"]; ok {
		t.Fatalf("Max-Age=0 cookie kept: %+v", portal.Cookies)
	}
	plain := byName["plain-session"]
	if plain.Value != "simple" || plain.Path != "/" || !plain.Expires.IsZero() {
		t.Fatalf("cookie without attributes must be a session cookie: %+v", plain)
	}
}

func checkHivePortalRejection(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server, _ := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				w.Write([]byte(`{"message":"Cookie and authorization header is missing."}`))
			})
			portal := &Portal{Org: "77", Cookies: []PortalCookie{{Name: "hive-portal-production", Value: "test-cookie", Path: "/"}}}
			if _, err := portal.HiveBalance(context.Background(), server.Client(), server.URL, now); !errors.Is(err, ErrPortalLogin) {
				t.Fatalf("%v", err)
			}
		})
	}
	t.Run("500 hides cookie", func(t *testing.T) {
		server, _ := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"message":"portal broke for test-cookie"}`))
		})
		portal := &Portal{Org: "77", Cookies: []PortalCookie{{Name: "hive-portal-production", Value: "test-cookie", Path: "/"}}}
		_, err := portal.HiveBalance(context.Background(), server.Client(), server.URL, now)
		var rejected *ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Status != http.StatusInternalServerError {
			t.Fatalf("%v", err)
		}
		if strings.Contains(exposedText(err), "test-cookie") || !strings.Contains(rejected.Body, "[redacted]") {
			t.Fatalf("cookie value exposed: %s", rejected.Body)
		}
	})
	t.Run("500 hides replaced cookie", func(t *testing.T) {
		for _, tc := range []struct{ replacement, body string }{
			{"hive-portal-production=new-secret; Path=/; Max-Age=604800", `{"message":"old test-cookie and new new-secret"}`},
			{"hive-portal-production=; Path=/; Max-Age=0", `{"message":"old test-cookie"}`},
		} {
			t.Run(tc.replacement, func(t *testing.T) {
				server, _ := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Add("Set-Cookie", tc.replacement)
					w.WriteHeader(http.StatusInternalServerError)
					w.Write([]byte(tc.body))
				})
				portal := &Portal{Org: "77", Cookies: []PortalCookie{{Name: "hive-portal-production", Value: "test-cookie", Path: "/"}}}
				_, err := portal.HiveBalance(context.Background(), server.Client(), server.URL, now)
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != http.StatusInternalServerError {
					t.Fatalf("%v", err)
				}
				if text := exposedText(err); strings.Contains(text, "test-cookie") || strings.Contains(text, "new-secret") || !strings.Contains(rejected.Body, "[redacted]") {
					t.Fatalf("cookie value exposed after replacement: %s", rejected.Body)
				}
			})
		}
	})
	t.Run("redirect is not followed", func(t *testing.T) {
		targets := 0
		server, _ := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/elsewhere" {
				targets++
				w.Write([]byte(`{"data":{"billing_info":{"balance":"9"}}}`))
				return
			}
			w.Header().Add("Set-Cookie", "hive-portal-production=redirected; Path=/; Max-Age=604800")
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(http.StatusFound)
		})
		portal := &Portal{Org: "77", Cookies: []PortalCookie{{Name: "hive-portal-production", Value: "test-cookie", Path: "/"}}}
		_, err := portal.HiveBalance(context.Background(), server.Client(), server.URL, now)
		var rejected *ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Status != http.StatusFound || targets != 0 {
			t.Fatalf("status=%+v targets=%d err=%v", rejected, targets, err)
		}
		if len(portal.Cookies) != 1 || portal.Cookies[0].Value != "redirected" || !portal.Cookies[0].Expires.Equal(now.Add(7*24*time.Hour)) {
			t.Fatalf("%+v", portal.Cookies)
		}
	})
}

func checkHivePortalOrg(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, body, org, failure string
	}{
		{"default", `{"data":{"results":[{"id":3,"default":false},{"id":7,"default":true}]}}`, "7", ""},
		{"only", `{"data":{"results":[{"id":42,"name":"one"}]}}`, "42", ""},
		{"several without default", `{"data":{"results":[{"id":3},{"id":7,"default":false}]}}`, "", "Hive 조직을 고를 수 없음"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, calls := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/organization" {
					t.Errorf("wrong portal path %s", r.URL.Path)
				}
				w.Header().Add("Set-Cookie", "hive-portal-production=enlarged; Path=/; Max-Age=604800")
				w.Write([]byte(tc.body))
			})
			portal := &Portal{Cookies: []PortalCookie{{Name: "hive-portal-production", Value: "test-cookie", Path: "/"}}}
			err := portal.HiveOrg(context.Background(), server.Client(), server.URL, now)
			if tc.failure == "" {
				if err != nil || portal.Org != tc.org {
					t.Fatalf("org=%q err=%v", portal.Org, err)
				}
			} else if err == nil || err.Error() != tc.failure {
				t.Fatalf("org=%q err=%v", portal.Org, err)
			}
			if (*calls)[0].Cookie != "hive-portal-production=test-cookie" || (*calls)[0].Authorization != "" {
				t.Fatalf("%+v", (*calls)[0])
			}
			if len(portal.Cookies) != 1 || portal.Cookies[0].Value != "enlarged" || !portal.Cookies[0].Expires.Equal(now.Add(7*24*time.Hour)) {
				t.Fatalf("%+v", portal.Cookies)
			}
		})
	}
}

func checkCodexUsageLimitIsQuotaReached(t *testing.T) {
	t.Run("usage_limit_reached", assertUsageLimitReached)
	t.Run("headers kept", assertUsageLimitKeepsHeaders)
	t.Run("usage_not_included", assertUsageNotIncluded)
	t.Run("other type retries", assertOtherCodexTypeRetries)
	t.Run("invalid json retries", assertInvalidJSONRetries)
}

func checkPlain429KeepsBackoff(t *testing.T) {
	t.Run("429", assertSixRateLimitsUnavailable)
	t.Run("window below 100", assertBelowFullUnavailable)
	t.Run("503", func(t *testing.T) { assertUnavailableStatus(t, http.StatusServiceUnavailable) })
	t.Run("408", func(t *testing.T) { assertUnavailableStatus(t, http.StatusRequestTimeout) })
	t.Run("connection", assertConnectionStaysUnavailable)
	t.Run("full window stops", assertFullWindowStops)
}

func checkCompleteAttachesQuotaOnSuccessOnly(t *testing.T) {
	for _, status := range []int{200, 201, 400} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for k, values := range codexHeaders() {
				w.Header()[k] = values
			}
			w.WriteHeader(status)
		}))
		opts := CodexOptions(nil)
		opts.URL = srv.URL
		opts.Decode = func(io.Reader, StreamObserver) (Response, error) { return Response{Status: "completed"}, nil }
		q, err := NewClient(quotaAuth(t, "codex"), opts).Complete(context.Background(), Request{})
		srv.Close()
		if (q.Quota != nil) != (status < 300) || (err == nil) != (status < 300) {
			t.Fatalf("status=%d %+v %v", status, q, err)
		}
	}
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

func quotaHeader(name, used, minutes string) http.Header {
	h := http.Header{}
	h.Set("x-codex-"+name+"-used-percent", used)
	h.Set("x-codex-"+name+"-window-minutes", minutes)
	h.Set("x-codex-"+name+"-reset-at", "1791374400")
	return h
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

func assertBackoff(t *testing.T, waits []time.Duration) {
	if !reflect.DeepEqual(waits, backoff) {
		t.Fatalf("waits %v", waits)
	}
}

var backoff = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}

func assertUnavailableStatus(t *testing.T, status int) {
	body := []byte(`{"error":{"type":"usage_limit_reached","resets_at":1700000000}}`)
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), status, quotaHeader("primary", "100", "300"), body, 6)
	assertRetryLimit(t, err, calls, waits)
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

func assertSixRateLimitsUnavailable(t *testing.T) {
	body := []byte(`{"message":"slow test-access test-id"}`)
	_, calls, waits, err := runLimit(t, Options{}, http.StatusTooManyRequests, nil, body, 6)
	assertRetryLimit(t, err, calls, waits)
}

func assertInvalidJSONRetries(t *testing.T) {
	body := []byte(`{"error": not-json, "access_token":"test-access"}`)
	_, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, nil, body, 1)
	if err != nil || calls != 2 || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("calls %d waits %v err %v", calls, waits, err)
	}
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

func assertUsageLimitKeepsHeaders(t *testing.T) {
	header := quotaHeader("primary", "50", "300")
	body := []byte(`{"error":{"type":"usage_limit_reached"}}`)
	result, calls, waits, err := runLimit(t, CodexOptions(testAuth()), http.StatusTooManyRequests, header, body, 3)
	reached := assertQuotaReached(t, err, calls, waits)
	if len(reached.Quota.Windows) != 1 || reached.Quota.Windows[0].UsedPercent != 50 || result.Quota == nil || len(result.Quota.Windows) != 1 {
		t.Fatalf("429 windows lost: %+v %+v", reached.Quota, result.Quota)
	}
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

func codexHeaders() http.Header {
	h := make(http.Header)
	for k, v := range map[string]string{
		"x-codex-primary-used-percent": "1", "x-codex-primary-window-minutes": "10080", "x-codex-primary-reset-at": "1791374400",
		"x-codex-secondary-used-percent": "0", "x-codex-secondary-window-minutes": "0", "x-codex-secondary-reset-at": "",
		"x-codex-plan-type": "pro", "x-codex-credits-balance": "123.4500", "x-codex-credits-has-credits": "True", "x-codex-credits-unlimited": "False",
	} {
		h.Set(k, v)
	}
	return h
}

func checkOptionsQuota(t *testing.T) {
	parseErr := errors.New("quota parse failed")
	for _, tc := range []struct {
		name   string
		parser func([]byte) (Quota, error)
		noURL  bool
		want   Quota
		err    error
	}{
		{name: "custom", parser: func(raw []byte) (Quota, error) { return Quota{Plan: string(raw)}, nil }, want: Quota{Plan: "fixture quota"}},
		{name: "parse failure", parser: func([]byte) (Quota, error) { return Quota{}, parseErr }, err: parseErr},
		{name: "no parser", err: ErrQuotaUnsupported},
		{name: "no endpoint", parser: codexQuota, noURL: true, err: ErrQuotaUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; io.WriteString(w, "fixture quota") }))
			defer server.Close()
			opts := Options{QuotaURL: server.URL, Quota: tc.parser}
			if tc.noURL {
				opts.QuotaURL = ""
			}
			got, err := NewClient(testAuth(), opts).Quota(context.Background())
			if err != tc.err || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("quota=%+v err=%v", got, err)
			}
			if (calls == 0) != (tc.err == ErrQuotaUnsupported) {
				t.Fatalf("calls=%d", calls)
			}
		})
	}
}

func checkClaudeConsoleBalance(t *testing.T) {
	now := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		body, credits, state string
		invalid              bool
	}{
		{`{"amount":9974,"currency":"USD","promo_tranches":[]}`, "$99.74", "usable", false},
		{`{"amount":0,"currency":"USD"}`, "$0.00", "none", false},
		{`{"amount":-1,"currency":"USD"}`, "", "", true},
		{`{"currency":"USD"}`, "", "", true},
		{`{"amount":99.74,"currency":"USD"}`, "", "", true},
		{`{"amount":9974,"currency":"EUR"}`, "", "", true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			server, calls := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/organizations/key-org/prepaid/credits" || r.Header.Get("x-api-key") != "" {
					t.Error("wrong Console request")
				}
				w.Header().Set("Set-Cookie", "sessionKey=rotated-cookie; Path=/; HttpOnly; Secure")
				io.WriteString(w, tc.body)
			})
			portal := &Portal{Org: "key-org", SessionKey: "unused-session-key", Cookies: []PortalCookie{{Name: "sessionKey", Value: "console-cookie", Path: "/"}}}
			q, err := portal.ClaudeBalance(context.Background(), server.Client(), server.URL, now)
			if tc.invalid {
				if !errors.Is(err, ErrQuotaFormat) {
					t.Fatalf("%+v %v", q, err)
				}
			} else if err != nil || q.Credits != tc.credits || q.CreditState != tc.state || len(q.Windows) != 0 {
				t.Fatalf("%+v %v", q, err)
			}
			call := (*calls)[0]
			if call.Cookie != "sessionKey=console-cookie" || call.Authorization != "" || call.Organization != "" || call.Accept != "application/json" {
				t.Fatalf("%+v", call)
			}
			if len(portal.Cookies) != 1 || portal.Cookies[0].Value != "rotated-cookie" {
				t.Fatalf("Console cookie not replaced: %+v", portal.Cookies)
			}
		})
	}
}

func checkClaudeConsoleRejection(t *testing.T) {
	for _, status := range []int{401, 403, 404, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server, _ := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Set-Cookie", "sessionKey=rotated-cookie; Path=/")
				w.WriteHeader(status)
				io.WriteString(w, `{"message":"console-cookie rotated-cookie"}`)
			})
			portal := &Portal{Org: "key-org", Cookies: []PortalCookie{{Name: "sessionKey", Value: "console-cookie", Path: "/"}}}
			_, err := portal.ClaudeBalance(context.Background(), server.Client(), server.URL, time.Time{})
			if status != 500 {
				if !errors.Is(err, ErrPortalLogin) {
					t.Fatal(err)
				}
			} else {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != status || !strings.Contains(rejected.Body, "[redacted]") {
					t.Fatalf("%v", err)
				}
			}
			if text := exposedText(err); strings.Contains(text, "console-cookie") || strings.Contains(text, "rotated-cookie") {
				t.Fatal("Console error exposed cookie")
			}
		})
	}
}

func checkClaudeKeyOrganization(t *testing.T) {
	for _, tc := range []struct {
		name, org string
		status    int
	}{
		{"organization header", "key-org", 200},
		{"missing header", "", 200},
		{"unauthorized", "", 401},
		{"non-200 success", "key-org", 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := &Auth{Provider: "claude", APIKey: "sk-ant-test-secret", WorkspaceID: "wrkspc_test"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/models?limit=100" || r.Header.Get("x-api-key") != auth.APIKey || r.Header.Get("anthropic-workspace-id") != auth.WorkspaceID || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
					t.Error("wrong key organization request")
				}
				w.Header().Set("anthropic-organization-id", tc.org)
				w.WriteHeader(tc.status)
				io.WriteString(w, `{"message":"sk-ant-test-secret"}`)
			}))
			defer server.Close()
			client := NewClient(auth, Options{OrganizationHeader: "anthropic-organization-id", ModelsURL: server.URL + "/models?limit=100", Headers: func(string) map[string]string {
				return map[string]string{"anthropic-version": "2023-06-01"}
			}})
			transport := client.http.Transport
			client.http.Transport = quotaTransport(func(req *http.Request) (*http.Response, error) {
				deadline, ok := req.Context().Deadline()
				if !ok || deadline.After(time.Now().Add(portalTimeout)) {
					t.Error("organization request has no bounded deadline")
				}
				return transport.RoundTrip(req)
			})
			org, err := client.Organization(context.Background())
			client.http.Transport = transport
			if tc.status != 200 {
				accessErr := client.CheckAccess(context.Background())
				if err == nil || !reflect.DeepEqual(err, accessErr) || strings.Contains(exposedText(err), auth.APIKey) || org != "" {
					t.Fatalf("org=%q err=%v access=%v", org, err, accessErr)
				}
			} else if tc.org == "" {
				if err == nil || err.Error() != "조직 id가 없음" || org != "" {
					t.Fatalf("org=%q err=%v", org, err)
				}
			} else if err != nil || org != tc.org {
				t.Fatalf("org=%q err=%v", org, err)
			}
		})
	}
}
