package codex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCodexCatalogReadsMaxContextWindow(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   map[string]int
	}{
		{"models", 200, `{"models":[{"slug":"gpt-6.1-sol","context_window":272000,"max_context_window":872000,"extra":true},{"slug":"gpt-5.5","context_window":123,"max_context_window":272000}]}`, map[string]int{"gpt-6.1-sol": 872000, "gpt-5.5": 272000}},
		{"no maximum", 200, `{"models":[{"slug":"absent","context_window":272000},{"slug":"zero","max_context_window":0},{"slug":"negative","max_context_window":-1}]}`, map[string]int{}},
		{"server error", 500, `{"error":"catalog-access catalog-refresh catalog-id","access_token":"other-secret"}`, nil},
		{"unauthorized", 401, `Bearer catalog-access`, nil},
		{"broken JSON", 200, `{"models":`, nil},
		{"wrong type", 200, `{"models":[{"slug":"test","max_context_window":"catalog-access"}]}`, nil},
		{"trailing JSON", 200, `{"models":[]} {}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var mu sync.Mutex
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				calls++
				mu.Unlock()
				if r.Method != http.MethodGet || r.URL.Path != "/models" || r.URL.RawQuery != "client_version=0.159.0" {
					t.Errorf("unexpected catalog request: %s %s", r.Method, r.URL)
				}
				for key, want := range map[string]string{
					"Authorization":      "Bearer catalog-access",
					"ChatGPT-Account-ID": "account",
					"Originator":         "codex_cli_rs",
					"User-Agent":         "codex_cli_rs",
				} {
					if r.Header.Get(key) != want {
						t.Errorf("header %s did not match", key)
					}
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || len(body) != 0 {
					t.Errorf("GET body = %q, %v", body, err)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			auth := &Auth{AccessToken: "catalog-access", RefreshToken: "catalog-refresh", IDToken: "catalog-id", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}
			c := NewClient(auth, Options{
				CatalogURL: s.URL + "/models?client_version=0.159.0",
				Wait: func(context.Context, time.Duration) error {
					t.Error("catalog must not back off")
					return errors.New("unexpected wait")
				},
			})
			got, err := c.Catalog(context.Background())
			mu.Lock()
			count := calls
			mu.Unlock()
			if count != 1 {
				t.Fatalf("catalog requests = %d, want 1", count)
			}
			if tc.want != nil {
				if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("windows = %v, error = %v; want %v", got, err, tc.want)
				}
				return
			}
			if err == nil || got != nil {
				t.Fatalf("windows = %v, error = %v; want error only", got, err)
			}
			for _, secret := range []string{"catalog-access", "catalog-refresh", "catalog-id", "other-secret"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("catalog error exposed a token")
				}
			}
		})
	}
}

type catalogTransport func(*http.Request) (*http.Response, error)

func (f catalogTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestCodexCatalogDefaultEndpoint(t *testing.T) {
	c := NewClient(&Auth{AccessToken: "access", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}, Options{})
	c.http.Transport = catalogTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0" {
			t.Errorf("unexpected default endpoint: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"models":[]}`))}, nil
	})
	if _, err := c.Catalog(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCodexCatalogRequestErrors(t *testing.T) {
	c := NewClient(&Auth{AccessToken: "catalog-access", ExpiresAt: time.Now().Add(time.Hour)}, Options{CatalogURL: "http://catalog.test"})
	calls := 0
	c.http.Transport = catalogTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("network error catalog-access")
	})
	if _, err := c.Catalog(context.Background()); err == nil || strings.Contains(err.Error(), "catalog-access") {
		t.Fatalf("network error absent or unsafe: %v", err)
	}
	if calls != 1 {
		t.Fatalf("network attempts = %d, want 1", calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Catalog(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request = %v", err)
	}
	c.opts.CatalogURL = ":catalog-access"
	if _, err := c.Catalog(context.Background()); err == nil || strings.Contains(err.Error(), "catalog-access") {
		t.Fatalf("invalid endpoint error absent or unsafe: %v", err)
	}
	if _, err := NewClient(nil, Options{}).Catalog(context.Background()); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("missing auth = %v", err)
	}
}

func TestCodexCatalogRefreshesBeforeGET(t *testing.T) {
	for _, expiresIn := range []time.Duration{-time.Hour, 30 * time.Second, 61 * time.Second} {
		t.Run(expiresIn.String(), func(t *testing.T) {
			now := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.Path)
				if r.URL.Path == "/token" {
					fmt.Fprint(w, `{"access_token":"fresh","refresh_token":"refresh","expires_in":3600}`)
					return
				}
				want := "Bearer old"
				if expiresIn <= time.Minute {
					want = "Bearer fresh"
				}
				if r.Header.Get("Authorization") != want {
					t.Errorf("catalog used wrong credentials")
				}
				fmt.Fprint(w, `{"models":[{"slug":"model","max_context_window":872000}]}`)
			}))
			defer server.Close()
			auth := &Auth{AccessToken: "old", RefreshToken: "refresh", AccountID: "account", ExpiresAt: now.Add(expiresIn), path: filepath.Join(t.TempDir(), "auth.json")}
			if err := saveAuth(auth); err != nil {
				t.Fatal(err)
			}
			client := NewClient(auth, Options{CatalogURL: server.URL + "/models", TokenURL: server.URL + "/token", Now: func() time.Time { return now }})
			windows, err := client.Catalog(context.Background())
			want := []string{"/models"}
			if expiresIn <= time.Minute {
				want = []string{"/token", "/models"}
			}
			if err != nil || windows["model"] != 872000 || !reflect.DeepEqual(calls, want) {
				t.Fatalf("windows=%v calls=%v err=%v", windows, calls, err)
			}
		})
	}
}
