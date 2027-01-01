package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A direct subscription uses only OAuth. A key in the same company remains independent.
func TestClaudeSubscription(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	var exchanges, replies atomic.Int32
	server := testdir.ProviderServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "api.github.com/repos/anthropics/claude-code/releases/latest":
			if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
				t.Error("credentials sent to the release server")
			}
			io.WriteString(w, `{"tag_name":"v2.1.300"}`)
		case "platform.claude.com/v1/oauth/token":
			claudeToken(t, w, r, &exchanges)
		case "api.anthropic.com/api/oauth/usage":
			if readKeyHeader(t, r.Header, "Authorization") == "fixture-access" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			checkClaudeHeaders(t, r)
			io.WriteString(w, `{"limits":[{"kind":"session","percent":15},{"kind":"weekly_all","percent":21},{"kind":"weekly_scoped","percent":30,"scope":{"model":{"display_name":"Fable"}}}]}`)
		case "api.anthropic.com/v1/models":
			checkClaudeHeaders(t, r)
			if r.URL.Query().Get("client_version") != "" {
				t.Error("Codex query on Claude catalog")
			}
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
		case "api.anthropic.com/v1/messages":
			checkClaudeHeaders(t, r)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("anthropic-ratelimit-unified-5h-utilization", "0.25")
			accountMessages(t, w, r, replies.Add(1) > 1)
		default:
			t.Errorf("unexpected request %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	loginClaude(t, c, events)
	if errors := refreshErrors(t, c); len(errors) > 0 || exchanges.Load() != 1 {
		t.Fatal(errors, exchanges.Load())
	}
	checkClaudeWindows(t, c, 85)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "title.txt"), accountBook)
	path := c.createWithModel(repo, "Read title.txt", "full", modelTarget("claude", "chat"))
	c.waitReply(events, path, accountTitle)
	checkClaudeWindows(t, c, 75)
	var usage store.UsageReport
	c.get("/api/usage?by=model", &usage)
	if u := usage.Total; u.Calls == 0 || u.Subscriptions != u.Calls || u.CLI != 0 {
		t.Fatalf("calls that the subscription pays: %+v", u)
	}
	c.call("POST", "/api/accounts", wire{"provider": "anthropic", "key": "direct-key"}, 200)
	c.call("PUT", "/api/accounts/order", wire{"group": "anthropic", "accounts": []string{"anthropic", "claude"}}, 200)
	c.call("DELETE", "/api/accounts/claude", nil, 200)
	accountWantQuota(t, c, "anthropic", "")
}

func checkClaudeHeaders(t *testing.T, r *http.Request) {
	t.Helper()
	if readKeyHeader(t, r.Header, "Authorization") != "renewed-secret" || r.Header.Get("ChatGPT-Account-ID") != "" ||
		r.Header.Get("x-app") != "cli" || !strings.Contains(r.Header.Get("anthropic-beta"), "oauth-") || r.UserAgent() != "claude-cli/2.1.300 (external, cli)" {
		t.Error("unexpected Claude subscription headers")
	}
}

func claudeToken(t *testing.T, w http.ResponseWriter, r *http.Request, exchanges *atomic.Int32) {
	t.Helper()
	var data map[string]string
	if r.UserAgent() != "claude-cli/2.1.300 (external, cli)" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&data) != nil || data["client_id"] == "" {
		t.Error("invalid token request")
	}
	if data["grant_type"] == "refresh_token" {
		if data["refresh_token"] != "fixture-refresh" {
			t.Error("unexpected refresh token")
		}
		exchanges.Add(1)
		io.WriteString(w, `{"access_token":"renewed-secret","refresh_token":"rotated-secret","expires_in":3600}`)
		return
	}
	if data["grant_type"] != "authorization_code" || data["code"] != "approved" || data["code_verifier"] == "" || data["state"] == "" {
		t.Error("invalid authorization code exchange")
	}
	io.WriteString(w, `{"access_token":"fixture-access","refresh_token":"fixture-refresh","expires_in":3600,"account":{"uuid":"member","email_address":"member@example.org"}}`)
}

func loginClaude(t *testing.T, c *testConsole, events consoleEvents) {
	t.Helper()
	const endpoint = "/api/accounts/login"
	c.call("POST", endpoint, wire{"provider": "claude", "device": true}, 400)
	start := func() *url.URL {
		var login struct{ Provider, URL string }
		if json.Unmarshal(c.call("POST", endpoint, wire{"provider": "claude"}, 200), &login) != nil || login.Provider != "claude" {
			t.Fatal("no Claude login")
		}
		u, err := url.Parse(login.URL)
		if err != nil || u.Host != "claude.com" || u.Path != "/cai/oauth/authorize" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("code_challenge") == "" {
			t.Fatal("invalid authorization URL")
		}
		callback, err := url.Parse(u.Query().Get("redirect_uri"))
		if err != nil || callback.Hostname() != "localhost" || callback.Port() == "" || callback.Path != "/callback" {
			t.Fatal("invalid Claude callback")
		}
		callback.RawQuery = url.Values{"code": {"approved"}, "state": {u.Query().Get("state")}}.Encode()
		return callback
	}
	denied := start()
	denied.RawQuery += "&error=access_denied"
	checkLoginCallback(t, c, denied, 400)
	accountsAfterSettings(t, c, events, func(raw string) bool { return strings.Contains(raw, "access_denied") })
	for range 2 {
		checkLoginCallback(t, c, start(), http.StatusFound)
		accountsAfterSettings(t, c, events, func(raw string) bool {
			if strings.Contains(raw, "fixture-") || strings.Contains(raw, `"account":"claude-2"`) {
				t.Fatal("secret leaked or repeated login duplicated account")
			}
			return strings.Contains(raw, "member@example.org") && strings.Contains(raw, `"kind":"subscription"`) && !strings.Contains(raw, `"login":{`)
		})
	}
}

func checkClaudeWindows(t *testing.T, c *testConsole, remaining float64) {
	t.Helper()
	var result struct {
		Accounts []struct {
			Account string
			Windows []struct {
				Label     string
				Remaining float64 `json:"remaining_percent"`
			}
		}
	}
	c.get("/api/accounts", &result)
	for _, account := range result.Accounts {
		if account.Account != "claude" {
			continue
		}
		windows := account.Windows
		if len(windows) != 3 || windows[0].Remaining != remaining || windows[1].Remaining != 79 || windows[2].Remaining != 70 || !strings.Contains(windows[2].Label, "Fable") {
			t.Fatal(windows)
		}
		return
	}
	t.Fatal("missing Claude subscription")
}
