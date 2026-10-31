package codex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func checkCodexPortalBalance(t *testing.T) {
	for _, tc := range []struct {
		body, credits, state string
	}{
		{`{"object":"credit_summary","total_available":166.8905086,"total_granted":169,"total_paid_available":0,"total_used":2.1094914,"grants":{"data":[]}}`, "$166.89", "usable"},
		{`{"total_available":0,"total_granted":169}`, "$0.00", "none"},
		{`{"total_available":0.001}`, "$0.00", "usable"},
		{`{"total_available":1e-1000}`, "$0.00", "usable"},
		{`{"total_available":-0}`, "$0.00", "none"},
		{`{"total_used":0,"total_granted":169}`, "", ""},
		{`{"total_available":null}`, "", ""},
		{`{"total_available":"166.89"}`, "", ""},
		{`{"total_available":-1}`, "", ""},
		{`{"total_available":-1e-1000}`, "", ""},
		{`{"total_available":1e1000}`, "", ""},
		{`{"total_available":NaN}`, "", ""},
		{`{"total_available":0`, "", ""},
		{`{"object":"other","total_available":1}`, "", ""},
		{`{"object":null,"total_available":1}`, "", ""},
	} {
		t.Run(tc.body, func(t *testing.T) {
			server, calls := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/dashboard/billing/credit_grants" || r.Header.Get("x-api-key") != "" || r.Header.Get("ChatGPT-Account-ID") != "" {
					t.Error("wrong Codex portal request")
				}
				w.Header().Add("Set-Cookie", "platform-cookie=api-cookie; Path=/")
				io.WriteString(w, tc.body)
			})
			portal := codexPortal()
			before := append([]PortalCookie(nil), portal.Cookies...)
			q, err := portal.CodexBalance(context.Background(), server.Client(), server.URL, time.Time{})
			if tc.credits == "" {
				if !errors.Is(err, ErrQuotaFormat) || !reflect.DeepEqual(q, Quota{}) {
					t.Fatalf("quota=%+v err=%v", q, err)
				}
			} else if err != nil || q.Credits != tc.credits || q.CreditState != tc.state || len(q.Windows) != 0 {
				t.Fatalf("quota=%+v err=%v", q, err)
			}
			if len(*calls) != 1 || (*calls)[0].Authorization != "Bearer "+portal.SessionKey || (*calls)[0].Organization != portal.Org || (*calls)[0].Cookie != "" || (*calls)[0].Accept != "application/json" {
				t.Fatalf("calls=%+v", *calls)
			}
			if !reflect.DeepEqual(before, portal.Cookies) || portal.SessionKey != "browser-session-secret" {
				t.Fatal("API response changed platform credentials")
			}
		})
	}
}

func checkCodexPortalRejection(t *testing.T) {
	for _, status := range []int{302, 401, 403, 404, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			targets := 0
			server, calls := portalServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirect-target" {
					targets++
				}
				w.Header().Set("Location", "/redirect-target")
				w.Header().Add("Set-Cookie", "session=returned-cookie-secret; Path=/")
				w.WriteHeader(status)
				io.WriteString(w, `{"message":"browser-session-secret returned-cookie-secret"}`)
			})
			portal := codexPortal()
			before := append([]PortalCookie(nil), portal.Cookies...)
			_, err := portal.CodexBalance(context.Background(), server.Client(), server.URL, time.Time{})
			if status == 401 || status == 403 {
				if !errors.Is(err, ErrPortalLogin) {
					t.Fatal(err)
				}
			} else {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != status || !strings.Contains(rejected.Body, "[redacted]") {
					t.Fatalf("err=%v", err)
				}
			}
			if text := exposedText(err); strings.Contains(text, portal.SessionKey) || strings.Contains(text, "returned-cookie-secret") {
				t.Fatal("portal rejection exposed credentials")
			}
			if targets != 0 || len(*calls) != 1 || !reflect.DeepEqual(before, portal.Cookies) {
				t.Fatalf("targets=%d calls=%d cookies=%+v", targets, len(*calls), portal.Cookies)
			}
		})
	}
}

func checkCodexPortalCredentials(t *testing.T) {
	for _, tc := range []struct{ name, org, session string }{
		{"missing session", "org-key", ""},
		{"missing organization", "", "browser-session-secret"},
		{"blank session", "org-key", " \t"},
		{"trimmed session", "org-key", "browser-session-secret "},
		{"trimmed organization", " org-key", "browser-session-secret"},
		{"invalid session", "org-key", "browser-session-secret\r\nInjected: value"},
		{"invalid organization", "org-key\x00", "browser-session-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: quotaTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return nil, errors.New("must not send")
			})}
			portal := &Portal{Org: tc.org, SessionKey: tc.session}
			if _, err := portal.CodexBalance(context.Background(), client, CodexPortalBase, time.Time{}); !errors.Is(err, ErrPortalLogin) || calls != 0 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func checkPortalRequestFailures(t *testing.T) {
	for _, mode := range []string{"connect", "read", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			client := &http.Client{Transport: quotaTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := req.Context().Deadline()
				if !ok || deadline.After(time.Now().Add(portalTimeout)) {
					t.Error("portal request has no bounded deadline")
				}
				secretErr := errors.New("browser-session-secret returned-cookie-secret")
				if mode == "cancel" {
					cancel()
					return nil, req.Context().Err()
				}
				if mode == "connect" {
					return nil, secretErr
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(streamErrorReader{message: secretErr.Error()})}, nil
			})}
			_, err := codexPortal().CodexBalance(ctx, client, CodexPortalBase, time.Time{})
			want := ErrProviderUnavailable
			if mode == "cancel" {
				want = context.Canceled
			}
			if !errors.Is(err, want) || calls != 1 || strings.Contains(err.Error(), "secret") {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func checkCodexKeyOrganization(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		org                   []string
		status                int
		unsupported, canceled bool
	}{
		{name: "key organization", org: []string{"org-key"}, status: 200},
		{name: "missing organization", status: 200},
		{name: "blank organization", org: []string{" \t"}, status: 200},
		{name: "invalid organization", org: []string{"org-key\r\nsecret"}, status: 200},
		{name: "ambiguous organization", org: []string{"org-key", "other"}, status: 200},
		{name: "unauthorized", status: 401},
		{name: "non-200 success", org: []string{"org-key"}, status: 201},
		{name: "unsupported", unsupported: true},
		{name: "canceled", canceled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := codexKeyAuth()
			opts := CodexOptions(auth)
			if opts.OrganizationHeader != "openai-organization" {
				t.Fatal("wrong key organization preset")
			}
			if tc.unsupported {
				opts = CodexOptions(testAuth())
			}
			opts.NoRefresh = true
			client := NewClient(auth, opts)
			calls := 0
			client.http.Transport = quotaTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := req.Context().Deadline()
				if !ok || deadline.After(time.Now().Add(portalTimeout)) {
					t.Error("organization request has no bounded deadline")
				}
				if req.Method != http.MethodGet || req.URL.String() != opts.ModelsURL || req.Header.Get("Authorization") != "Bearer "+auth.APIKey || req.Header.Get("Cookie") != "" || req.Header.Get("OpenAI-Organization") != "" || req.Header.Get("x-api-key") != "" {
					t.Error("wrong key organization request")
				}
				headers := make(http.Header)
				headers.Set("anthropic-organization-id", "wrong-provider-org")
				headers[http.CanonicalHeaderKey("openai-organization")] = tc.org
				return &http.Response{StatusCode: tc.status, Header: headers, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"message":%q}`, auth.APIKey)))}, nil
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			org, err := client.Organization(ctx)
			if tc.name == "key organization" {
				if err != nil || org != "org-key" {
					t.Fatalf("org=%q calls=%d err=%v", org, calls, err)
				}
				return
			}
			if err == nil || org != "" || strings.Contains(err.Error(), auth.APIKey) {
				t.Fatalf("org=%q err=%v", org, err)
			}
			if (tc.unsupported || tc.canceled) && calls != 0 {
				t.Fatal("unsupported or canceled lookup sent credentials")
			}
			if tc.canceled && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func codexPortal() *Portal {
	return &Portal{Org: "org-key", SessionKey: "browser-session-secret", Cookies: []PortalCookie{{Name: "platform-cookie", Value: "unused-platform-cookie", Path: "/"}}}
}
