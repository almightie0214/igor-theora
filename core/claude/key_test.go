package claude

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestClaudeAPIKeyRequestHeaders(t *testing.T) {
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []bool{true, false} {
		t.Run(fmt.Sprint("key=", key), func(t *testing.T) {
			auth := claudeAuth()
			if key {
				auth = &codex.Auth{Provider: "claude", APIKey: "test-api-key-0123456789"}
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				assertKeyHeaders(t, r, auth)
				if r.Method == http.MethodGet && r.URL.Path == "/models" {
					fmt.Fprint(w, `{"data":[{"id":"claude-test","max_input_tokens":200000}]}`)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/messages" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Write(fixture)
			}))
			defer server.Close()
			opts := Options(auth)
			opts.URL, opts.ModelsURL = server.URL+"/messages", server.URL+"/models"
			c := codex.NewClient(auth, opts)
			resp, err := c.Complete(context.Background(), codex.Request{Model: "claude-test"})
			if err != nil || resp.Status != "completed" {
				t.Fatalf("Complete: %+v %v", resp, err)
			}
			models, err := c.ModelWindows(context.Background())
			if err != nil || models["claude-test"] != 200000 || calls != 2 {
				t.Fatalf("models %v calls %d err %v", models, calls, err)
			}
			if key {
				if opts.QuotaURL != "" || len(opts.Headers("")) != 1 {
					t.Fatal("key preset has subscription options")
				}
				if _, err := c.Quota(context.Background()); !errors.Is(err, codex.ErrQuotaUnsupported) {
					t.Fatalf("Quota: %v", err)
				}
			}
		})
	}
}

func assertKeyHeaders(t *testing.T, r *http.Request, auth *codex.Auth) {
	want := map[string]string{"anthropic-version": "2023-06-01"}
	if auth.IsAPIKey() {
		want["x-api-key"] = auth.APIKey
		for _, header := range []string{"Authorization", "anthropic-beta", "x-app", "User-Agent"} {
			want[header] = ""
		}
	} else {
		want["x-api-key"] = ""
		want["Authorization"] = "Bearer " + auth.AccessToken
		want["anthropic-beta"] = "oauth-2025-04-20,claude-code-20250219"
		want["x-app"] = "cli"
		want["User-Agent"] = auth.UserAgent
	}
	for header, value := range want {
		if got := r.Header.Get(header); got != value {
			t.Errorf("header %s = %q; want %q", header, got, value)
		}
	}
}

func TestClaudeAPIKeyUnauthorizedNoRefresh(t *testing.T) {
	for _, noRefresh := range []bool{false, true} {
		for _, query := range []bool{false, true} {
			t.Run(fmt.Sprintf("NoRefresh=%t/query=%t", noRefresh, query), func(t *testing.T) {
				requests, tokens := 0, 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/token" {
						tokens++
					} else {
						requests++
					}
					w.WriteHeader(401)
					fmt.Fprint(w, "rejected test-api-key-0123456789")
				}))
				defer server.Close()
				auth := &codex.Auth{Provider: "claude", APIKey: "test-api-key-0123456789"}
				opts := Options(auth)
				opts.URL, opts.ModelsURL, opts.TokenURL = server.URL, server.URL, server.URL+"/token"
				opts.NoRefresh = noRefresh
				c := codex.NewClient(auth, opts)
				var err error
				if query {
					_, err = c.ModelWindows(context.Background())
				} else {
					_, err = c.Complete(context.Background(), codex.Request{Model: "claude-test"})
				}
				var rejected *codex.ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != 401 || rejected.Body != "claude API key rejected" {
					t.Fatalf("401: %v", err)
				}
				if requests != 1 || tokens != 0 {
					t.Fatalf("model requests %d token requests %d", requests, tokens)
				}
			})
		}
	}
}

func TestClaudeCreditExhausted(t *testing.T) {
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
		var rejected *codex.ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Status != 400 {
			t.Fatalf("other bad request: %v", err)
		}
	}
}
