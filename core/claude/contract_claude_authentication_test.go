//theora:reads core/claude/testdata/**

package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestClaudeAuthentication(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ClaudeHeadersAndRejection", checkClaudeHeadersAndRejection},
		{"ClaudeAPIKeyRequestHeaders", checkClaudeAPIKeyRequestHeaders},
		{"ClaudeAPIKeyUnauthorizedNoRefresh", checkClaudeAPIKeyUnauthorizedNoRefresh},
		{"ClaudeWorkspaceKeyReload", checkClaudeWorkspaceKeyReload},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkClaudeHeadersAndRejection(t *testing.T) {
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
					"anthropic-version": "2023-06-01", "anthropic-beta": "oauth-2025-04-20,claude-code-20250219,thinking-binding-controls-2026-08-01",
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
			var rejected *codex.ErrRequestRejected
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

func checkClaudeAPIKeyRequestHeaders(t *testing.T) {
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, instructions, ttl, system string
		key                             bool
	}{
		{"key instructions", "rules", "", `[{"type":"text","text":"rules","cache_control":{"type":"ephemeral","ttl":"1h"}}]`, true},
		{"key chosen ttl", "rules", "5m", `[{"type":"text","text":"rules","cache_control":{"type":"ephemeral","ttl":"5m"}}]`, true},
		{"key no instructions", "", "", "", true},
		{"OAuth instructions", "rules", "", `[{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude."},{"type":"text","text":"rules","cache_control":{"type":"ephemeral","ttl":"1h"}}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := claudeAuth()
			if tc.key {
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
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				} else if tc.system == "" {
					if _, exists := body["system"]; exists {
						t.Errorf("unexpected system: %v", body["system"])
					}
				} else if !reflect.DeepEqual(body["system"], jsonValue(t, []byte(tc.system))) {
					t.Errorf("system = %v; want %s", body["system"], tc.system)
				}
				w.Write(fixture)
			}))
			defer server.Close()
			opts := Options(auth)
			opts.URL, opts.ModelsURL = server.URL+"/messages", server.URL+"/models"
			c := codex.NewClient(auth, opts)
			resp, err := c.Complete(context.Background(), codex.Request{Model: "claude-test", Instructions: tc.instructions, CacheTTL: tc.ttl})
			if err != nil || resp.Status != "completed" {
				t.Fatalf("Complete: %+v %v", resp, err)
			}
			models, err := c.ModelWindows(context.Background())
			if err != nil || models["claude-test"] != 200000 || calls != 2 {
				t.Fatalf("models %v calls %d err %v", models, calls, err)
			}
			if tc.key {
				if opts.QuotaURL != "" || len(opts.Headers("")) != 3 {
					t.Fatal("key preset has subscription options")
				}
				if _, err := c.Quota(context.Background()); !errors.Is(err, codex.ErrQuotaUnsupported) {
					t.Fatalf("Quota: %v", err)
				}
			}
		})
	}
}

func checkClaudeAPIKeyUnauthorizedNoRefresh(t *testing.T) {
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

func checkClaudeWorkspaceKeyReload(t *testing.T) {
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "claude-auth.json")
	var auth *codex.Auth
	var client *codex.Client
	var workspace string
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		assertKeyHeaders(t, r, auth)
		if got := r.Header.Get("anthropic-workspace-id"); got != workspace {
			t.Errorf("workspace header = %q; want %q", got, workspace)
		}
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"claude-test","max_input_tokens":200000}]}`)
			return
		}
		w.Write(fixture)
	}))
	defer server.Close()
	for _, next := range []string{"", "wrkspc_first", "wrkspc_second", ""} {
		workspace = next
		data, err := json.Marshal(map[string]string{"provider": "claude", "api_key": "test-api-key-0123456789", "workspace_id": workspace})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if auth == nil {
			auth, err = codex.LoadAuth(path)
		} else {
			err = auth.Reload()
		}
		if err != nil {
			t.Fatal(err)
		}
		calls = 0
		if client == nil {
			opts := Options(auth)
			opts.URL, opts.ModelsURL = server.URL+"/messages", server.URL+"/models"
			client = codex.NewClient(auth, opts)
		}
		resp, err := client.Complete(t.Context(), codex.Request{Model: "claude-test"})
		if err != nil || resp.Status != "completed" {
			t.Fatalf("Complete: %+v %v", resp, err)
		}
		models, err := client.ModelWindows(t.Context())
		if err != nil || models["claude-test"] != 200000 || calls != 2 {
			t.Fatalf("models %v calls %d err %v", models, calls, err)
		}
	}
}

func assertKeyHeaders(t *testing.T, r *http.Request, auth *codex.Auth) {
	want := map[string]string{"anthropic-version": "2023-06-01", "anthropic-beta": "thinking-binding-controls-2026-08-01"}
	if auth.IsAPIKey() {
		want["x-api-key"] = auth.APIKey
		for _, header := range []string{"Authorization", "x-app", "User-Agent"} {
			want[header] = ""
		}
	} else {
		want["x-api-key"] = ""
		want["Authorization"] = "Bearer " + auth.AccessToken
		want["anthropic-beta"] = "oauth-2025-04-20,claude-code-20250219,thinking-binding-controls-2026-08-01"
		want["x-app"] = "cli"
		want["User-Agent"] = auth.UserAgent
	}
	for header, value := range want {
		if got := r.Header.Get(header); got != value {
			t.Errorf("header %s = %q; want %q", header, got, value)
		}
	}
}
