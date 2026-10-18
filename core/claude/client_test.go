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

func TestClaudeHeadersAndRejection(t *testing.T) {
	const access, refresh = "claude-test-access", "claude-test-refresh"
	const userAgent = "claude-cli/2.1.0 (external, cli)"
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "POST" || r.URL.Path != "/v1/messages" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				for key, want := range map[string]string{
					"anthropic-version": "2023-06-01", "anthropic-beta": "oauth-2025-04-20,claude-code-20250219",
					"User-Agent": userAgent, "x-app": "cli", "Authorization": "Bearer " + access,
					"Content-Type": "application/json", "Accept": "text/event-stream",
				} {
					if got := r.Header.Get(key); got != want {
						t.Errorf("header %s = %q; want %q", key, got, want)
					}
				}
				if status == http.StatusOK {
					w.Header().Set("Content-Type", "text/event-stream")
					w.Write(fixture)
				} else {
					w.WriteHeader(status)
					fmt.Fprintf(w, `{"error":{"message":"rejected %s %s","access_token":"%s","refresh_token":"%s"}}`, access, refresh, access, refresh)
				}
			}))
			defer server.Close()
			auth := &codex.Auth{Provider: "claude", AccessToken: access, RefreshToken: refresh, UserAgent: userAgent, ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
			opts := Options(auth)
			opts.URL = server.URL + "/v1/messages"
			resp, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Provider: "claude", Model: "configured-model", RunID: "headers-test", Items: []codex.Item{{Kind: "message", Role: "user", Text: "Hello"}}})
			if calls != 1 {
				t.Fatalf("calls = %d; want 1 (no retries)", calls)
			}
			if status == http.StatusOK {
				if err != nil || resp.Status != "completed" || len(resp.Items) != 1 || resp.Items[0].Text != "Hello world" || resp.Usage.CachedInput != 20 {
					t.Fatalf("Messages decode through Client: %+v, %v", resp, err)
				}
				return
			}
			var rejected *codex.ErrProviderRejected
			if !errors.As(err, &rejected) || rejected.Status != status || !strings.Contains(rejected.Body, "rejected") {
				t.Fatalf("rejection = %v", err)
			}
			for _, secret := range []string{access, refresh} {
				if strings.Contains(rejected.Body, secret) || strings.Contains(err.Error(), secret) {
					t.Fatal("rejection leaked a token")
				}
			}
		})
	}
}

func TestLiveSmokeClaude(t *testing.T) {
	if os.Getenv("THEORA_LIVE") != "1" {
		t.Skip("THEORA_LIVE is not set")
	}
	auth, err := codex.LoadAuth("../../.theora/config/claude-auth.json")
	if errors.Is(err, codex.ErrNotLoggedIn) {
		t.Skip("claude-auth.json is absent")
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	resp, err := codex.NewClient(auth, Options(auth)).Complete(ctx, codex.Request{Provider: "claude", Model: "claude-sonnet-4-6", Effort: "high", RunID: "live-smoke-claude", Items: []codex.Item{{Kind: "message", Role: "user", Text: "respond with the single word pong"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "completed" {
		t.Fatalf("status %s: %s", resp.Status, resp.Error)
	}
	for _, item := range resp.Items {
		if item.Kind == "message" && item.Text == "pong" {
			return
		}
	}
	t.Fatal("response did not contain the single word pong")
}
