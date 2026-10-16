package codex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func quotaAuth(t *testing.T, provider string) *Auth {
	a := &Auth{Provider: provider, AccessToken: "test-access", RefreshToken: "test-refresh", AccountID: "test-account", ExpiresAt: time.Now().Add(time.Hour), path: filepath.Join(t.TempDir(), "auth.json")}
	if err := saveAuth(a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCodexQuotaDecodesWhamUsage(t *testing.T) {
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

// The wham/usage credits fields set CreditState; a missing field leaves it
// unknown so the stored value survives (§17.39-2).
func TestCodexQuotaCreditState(t *testing.T) {
	data, err := os.ReadFile("testdata/wham.json")
	if err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]string{`"has_credits":true,"unlimited":false`: "usable", `"has_credits":false,"unlimited":true`: "usable", `"has_credits":false,"unlimited":false`: "none", `"unlimited":false`: ""} {
		q, err := codexQuota([]byte(strings.Replace(string(data), `"has_credits":true,"unlimited":false`, body, 1)))
		if err != nil || q.CreditState != want {
			t.Fatalf("%s: %+v %v", body, q, err)
		}
	}
}

func TestXAIQuotaDecodesBilling(t *testing.T) {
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

// A fresh period omits the percent: 0%, not a format error.
func TestXAIQuotaFreshPeriod(t *testing.T) {
	if q, err := xaiQuota([]byte(`{"config":{"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","end":"2026-10-22T15:32:35.594638+00:00"}}}`)); err != nil || len(q.Windows) != 1 || q.Windows[0].UsedPercent != 0 {
		t.Fatalf("%+v %v", q, err)
	}
}

// Billing prepaid balance or on-demand headroom makes credits usable; missing
// billing fields leave the state unknown (§17.39-2).
func TestXAIQuotaCreditState(t *testing.T) {
	data, err := os.ReadFile("testdata/billing.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to, want string }{
		{`"prepaidBalance":{"val":0}`, `"prepaidBalance":{"val":"12.5"}`, "usable"},
		{`"onDemandCap":{"val":0}`, `"onDemandCap":{"val":5}`, "usable"},
		{`"onDemandCap":{"val":0}`, `"onDemandCap":{"val":"bad"}`, "none"},
	} {
		body := strings.Replace(string(data), tc.from, tc.to, 1)
		if q, err := xaiQuota([]byte(body)); err != nil || q.CreditState != tc.want {
			t.Fatalf("%s: %+v %v", body, q, err)
		}
	}
	if q, err := xaiQuota([]byte(`{"config":{"creditUsagePercent":5,"currentPeriod":{"type":"T","end":"2026-10-08T12:00:00Z"}}}`)); err != nil || q.CreditState != "" {
		t.Fatalf("missing billing fields: %+v %v", q, err)
	}
}

func TestQuotaRefreshesOnce(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			a := quotaAuth(t, "codex")
			tokens, gets := 0, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					tokens++
					fmt.Fprint(w, `{"access_token":"next-access","expires_in":3600}`)
					return
				}
				gets++
				if gets == 1 || fail {
					w.WriteHeader(401)
					fmt.Fprint(w, "test-access next-access test-refresh")
					return
				}
				if r.Header.Get("Authorization") != "Bearer next-access" {
					t.Error("old token")
				}
				fmt.Fprint(w, `{"rate_limit":{"primary_window":null,"secondary_window":null}}`)
			}))
			defer srv.Close()
			_, err := NewClient(a, Options{QuotaURL: srv.URL, TokenURL: srv.URL}).Quota(context.Background())
			if tokens != 1 || gets != 2 || (err != nil) != fail {
				t.Fatalf("tokens=%d gets=%d err=%v", tokens, gets, err)
			}
			if err != nil && strings.Contains(err.Error(), "access") {
				t.Fatal("token leaked", err)
			}
		})
	}
}

func TestNoRefreshClientReturnsTokenExpired(t *testing.T) {
	for _, expired := range []bool{false, true} {
		for _, method := range []string{"quota", "catalog", "models", "complete"} {
			t.Run(fmt.Sprint(expired)+method, func(t *testing.T) {
				a := quotaAuth(t, "xai")
				if expired {
					a.ExpiresAt = time.Now()
				}
				requests := 0
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.WriteHeader(401) }))
				defer srv.Close()
				c := NewClient(a, Options{URL: srv.URL, TokenURL: srv.URL, QuotaURL: srv.URL, CatalogURL: srv.URL, ModelsURL: srv.URL, NoRefresh: true})
				var err error
				switch method {
				case "quota":
					_, err = c.Quota(context.Background())
				case "catalog":
					_, err = c.Catalog(context.Background())
				case "models":
					_, err = c.ModelWindows(context.Background())
				case "complete":
					_, err = c.Complete(context.Background(), Request{})
				}
				want := 1
				if expired {
					want = 0
				}
				if !errors.Is(err, ErrTokenExpired) || requests != want {
					t.Fatalf("%v requests=%d", err, requests)
				}
			})
		}
	}
}

func TestXAIModelWindows(t *testing.T) {
	a := quotaAuth(t, "xai")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("bad model request")
		}
		fmt.Fprint(w, `{"data":[{"id":"grok-test","context_length":500000},{"id":"grok-other"}]}`)
	}))
	defer srv.Close()
	opts := XAIOptions()
	if opts.ModelsURL != "https://api.x.ai/v1/models" {
		t.Fatal(opts.ModelsURL)
	}
	opts.ModelsURL = srv.URL
	windows, err := NewClient(a, opts).ModelWindows(context.Background())
	if err != nil || len(windows) != 2 || windows["grok-test"] != 500000 || windows["grok-other"] != 0 || calls != 1 {
		t.Fatalf("%v %v", windows, err)
	}
}

func TestQuotaInvalidAndUnsupported(t *testing.T) {
	if _, err := NewClient(nil, Options{}).Quota(context.Background()); !errors.Is(err, ErrQuotaUnsupported) {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `null`, `{`, strings.Repeat(" ", 64<<10) + `{"rate_limit":{}}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := NewClient(quotaAuth(t, "codex"), Options{QuotaURL: srv.URL}).Quota(context.Background())
		srv.Close()
		if !errors.Is(err, ErrQuotaFormat) {
			t.Fatalf("invalid body accepted: %v", err)
		}
	}
}
