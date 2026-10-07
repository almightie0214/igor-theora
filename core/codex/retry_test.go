package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		status, failures, calls int
		want                    []time.Duration
	}{
		{"429 then success", 429, 2, 3, []time.Duration{2 * time.Second, 4 * time.Second}},
		{"503 exhausted", 503, 6, 6, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}},
		{"400 immediate", 400, 1, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls <= tc.failures {
					w.WriteHeader(tc.status)
					return
				}
				respondText(t, w)
			}))
			defer s.Close()
			var waits []time.Duration
			_, err := NewClient(testAuth(), Options{URL: s.URL, Wait: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}).Complete(context.Background(), Request{})
			if calls != tc.calls || !reflect.DeepEqual(waits, tc.want) {
				t.Fatalf("calls %d delays %v", calls, waits)
			}
			switch tc.status {
			case 429:
				if err != nil {
					t.Fatal(err)
				}
			case 503:
				if !errors.Is(err, ErrProviderUnavailable) {
					t.Fatal(err)
				}
			case 400:
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != 400 {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestUnauthorizedRefreshesOnce(t *testing.T) {
	for _, always401 := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "second 401"}[always401], func(t *testing.T) {
			auth := testAuth()
			auth.path = filepath.Join(t.TempDir(), "auth.json")
			if err := saveAuth(auth); err != nil {
				t.Fatal(err)
			}
			calls, refreshes := 0, 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					refreshes++
					json.NewEncoder(w).Encode(map[string]any{"access_token": "new-access", "refresh_token": "new-refresh", "expires_in": 3600})
					return
				}
				calls++
				if calls == 1 || always401 {
					w.WriteHeader(401)
					return
				}
				if r.Header.Get("Authorization") != "Bearer new-access" {
					t.Error("stale access token")
				}
				respondText(t, w)
			}))
			defer s.Close()
			_, err := NewClient(auth, Options{URL: s.URL, TokenURL: s.URL + "/token"}).Complete(context.Background(), Request{})
			if calls != 2 || refreshes != 1 {
				t.Fatalf("calls %d refreshes %d", calls, refreshes)
			}
			if !always401 && err != nil {
				t.Fatal(err)
			}
			if always401 {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != 401 {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestNoTokenInErrors(t *testing.T) {
	t.Run("login", TestLoginTokenErrorsAreRedacted)
	var logs bytes.Buffer
	auth := testAuth()
	auth.path = filepath.Join(t.TempDir(), "auth.json")
	if err := saveAuth(auth); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"test-access","refresh_token":"test-refresh","expires_in":3600}`))
			return
		}
		w.WriteHeader(401)
		w.Write([]byte(`{"error":"test-access test-refresh test-id","code":"secret-code","access_token":"echo-access","refresh_token":"echo-refresh"}`))
	}))
	defer s.Close()
	client := NewClient(auth, Options{URL: s.URL, TokenURL: s.URL + "/token", Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	_, err := client.Complete(context.Background(), Request{})
	if err == nil {
		t.Fatal("expected rejection")
	}
	for _, secret := range []string{"test-access", "test-refresh", "test-id", "secret-code", "echo-access", "echo-refresh"} {
		if strings.Contains(err.Error()+logs.String(), secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
}

func TestRetryAfterAndRateLimitLog(t *testing.T) {
	var logs bytes.Buffer
	for _, tc := range []struct {
		header string
		want   time.Duration
	}{{"999", 120 * time.Second}, {"0", 0}, {"Mon, 05 Oct 2026 00:00:10 GMT", 10 * time.Second}, {"bad", 2 * time.Second}} {
		t.Run(tc.header, func(t *testing.T) {
			calls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls > 1 {
					respondText(t, w)
					return
				}
				w.Header().Set("Retry-After", tc.header)
				w.Header().Set("X-Codex-Reset", "test-access")
				w.Header().Set("Anthropic-Ratelimit-Tokens-Remaining", "17")
				w.Header().Set("Anthropic-Ratelimit-Requests-Reset", "test-refresh")
				w.WriteHeader(429)
			}))
			defer s.Close()
			now := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
			auth := testAuth()
			auth.ExpiresAt = now.Add(time.Hour)
			_, err := NewClient(auth, Options{URL: s.URL, Now: func() time.Time { return now }, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Wait: func(_ context.Context, d time.Duration) error {
				if d != tc.want {
					t.Errorf("delay %v", d)
				}
				return nil
			}}).Complete(context.Background(), Request{RunID: "run-1"})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	if strings.Contains(logs.String(), "test-access") || strings.Contains(logs.String(), "test-refresh") || !strings.Contains(logs.String(), "run-1") {
		t.Fatal(logs.String())
	}
	if !strings.Contains(logs.String(), `"Anthropic-Ratelimit-Tokens-Remaining":"17"`) || !strings.Contains(logs.String(), `"Anthropic-Ratelimit-Requests-Reset":"[redacted]"`) {
		t.Fatal("missing anthropic rate limit headers: " + logs.String())
	}
}

func TestExpiryRefreshAndFailurePreservesFile(t *testing.T) {
	auth := testAuth()
	auth.ExpiresAt = time.Now()
	auth.path = filepath.Join(t.TempDir(), "auth.json")
	original := []byte("original")
	if err := os.WriteFile(auth.path, original, 0600); err != nil {
		t.Fatal(err)
	}
	requests := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.WriteHeader(403) }))
	defer s.Close()
	_, err := NewClient(auth, Options{URL: s.URL + "/responses", TokenURL: s.URL + "/token"}).Complete(context.Background(), Request{})
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) || requests != 1 {
		t.Fatalf("%v calls=%d", err, requests)
	}
	got, _ := os.ReadFile(auth.path)
	if !bytes.Equal(got, original) {
		t.Fatal("file changed")
	}
}
