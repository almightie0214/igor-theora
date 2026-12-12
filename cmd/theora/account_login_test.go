package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

func accountSettingsEvent(t *testing.T, events <-chan consoleEvent) consoleEvent {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("settings event stream closed")
			}
			if event.Kind == "settings" {
				return event
			}
		case <-deadline:
			t.Fatal("no settings event")
		}
	}
}

// The console also notifies for its own background work, so wait for the state, not for one event.
func accountsAfterSettings(t *testing.T, c *testConsole, events <-chan consoleEvent, want func(string) bool) {
	t.Helper()
	for {
		accountSettingsEvent(t, events)
		if want(string(c.call("GET", "/api/accounts", nil, 200))) {
			return
		}
	}
}

func subscriptionServer(t *testing.T, releases *atomic.Int32) string {
	t.Helper()
	return testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "auth.x.ai/oauth2/device/code":
			io.WriteString(w, `{"device_code":"device-private","user_code":"123456","verification_uri_complete":"https://auth.x.ai/device","expires_in":600,"interval":5}`)
		case "platform.claude.com/v1/oauth/token":
			var body struct {
				Code     string
				Verifier string `json:"code_verifier"`
			}
			if r.UserAgent() != "claude-cli/2.1.300 (external, cli)" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Code != "approved" || body.Verifier == "" {
				t.Error("unexpected login exchange")
				http.Error(w, "invalid", 400)
				return
			}
			io.WriteString(w, `{"access_token":"fixture-access","refresh_token":"fixture-refresh","expires_in":3600,"account":{"uuid":"member","email_address":"member@example.org"}}`)
		case "api.github.com/repos/anthropics/claude-code/releases/latest":
			if r.Header.Get("Authorization") != "" {
				t.Error("unexpected release request")
			}
			switch releases.Add(1) {
			case 1:
				io.WriteString(w, `{"tag_name":"v2.1.300"}`)
			case 2:
				io.WriteString(w, `{"tag_name":"v2.1.301"}`)
			default:
				http.Error(w, "unavailable", 503)
			}
		case "api.anthropic.com/v1/models":
			if r.UserAgent() != "claude-cli/2.1.301 (external, cli)" {
				t.Errorf("catalog client: %s", r.UserAgent())
			}
			io.WriteString(w, `{"data":[{"id":"chat"}]}`)
		default:
			t.Errorf("unexpected login request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
}

func TestConsoleSubscriptionLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	var releases atomic.Int32
	c := startConsole(t, home, profile, subscriptionServer(t, &releases))
	events := c.events(t.Context(), "")
	var device struct{ URL, Code string }
	reply := c.call("POST", "/api/accounts/login", map[string]string{"provider": "xai"}, 200)
	if json.Unmarshal(reply, &device) != nil || device.URL != "https://auth.x.ai/device" || device.Code != "123456" || strings.Contains(string(reply), "device-private") {
		t.Fatal("missing device login address or code")
	}
	c.call("POST", "/api/accounts/login", map[string]string{"provider": "codex"}, 409)
	c.call("DELETE", "/api/accounts/login", nil, 200)
	raw := string(c.call("GET", "/api/accounts", nil, 200))
	if strings.Contains(raw, `"login":{`) || strings.Contains(raw, `"logged_in":true`) {
		t.Fatal("cancelled login left a session or account")
	}
	dir := filepath.Join(profile, ".theora", "secrets")
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) || len(entries) != 0 {
		t.Fatal("cancelled login left files", entries, err)
	}
	accountSettingsEvent(t, events)
	checkFailedLoginReason(t, c, events)
	callback := startClaudeLogin(t, c)
	checkLoginCallback(t, callback, http.StatusFound)
	accountsAfterSettings(t, c, events, func(raw string) bool {
		return strings.Contains(raw, `"email":"member@example.org"`) && strings.Contains(raw, `"kind":"subscription"`) && !strings.Contains(raw, `"login":{`)
	})
	checkClaudeVersions(t, c, dir, &releases)
}

func checkClaudeVersions(t *testing.T, c *testConsole, dir string, releases *atomic.Int32) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "claude-auth.json"))
	if err != nil || strings.Contains(string(data), "user_agent") {
		t.Fatal("unexpected Claude authentication file", err)
	}
	for _, want := range []int32{2, 3} {
		var choices usedChoices
		raw := c.call("POST", usedModelsPath+"/refresh", nil, 200)
		if json.Unmarshal(raw, &choices) != nil || len(choices.Problems) != 0 || len(choices.Models) != 1 || releases.Load() != want {
			t.Fatalf("release lookups %d, catalog %s", releases.Load(), raw)
		}
	}
}

func checkFailedLoginReason(t *testing.T, c *testConsole, events <-chan consoleEvent) {
	t.Helper()
	denied := startClaudeLogin(t, c)
	query := denied.Query()
	query.Set("error", "access_denied")
	denied.RawQuery = query.Encode()
	checkLoginCallback(t, denied, http.StatusBadRequest)
	accountsAfterSettings(t, c, events, func(raw string) bool {
		return strings.Contains(raw, "access_denied") && !strings.Contains(raw, `"logged_in":true`)
	})
}

func startClaudeLogin(t *testing.T, c *testConsole) *url.URL {
	t.Helper()
	var login struct{ Provider, URL string }
	body := map[string]string{"provider": "claude"}
	if json.Unmarshal(c.call("POST", "/api/accounts/login", body, 200), &login) != nil || login.Provider != "claude" {
		t.Fatal("login did not start")
	}
	raw := c.call("GET", "/api/accounts", nil, 200)
	if !strings.Contains(string(raw), `"login":`) || !strings.Contains(string(raw), "claude.com/cai/oauth") {
		t.Fatal("pending login is missing")
	}
	authorize, err := url.Parse(login.URL)
	if err != nil {
		t.Fatal(err)
	}
	callback, err := url.Parse(authorize.Query().Get("redirect_uri"))
	if err != nil || callback.Hostname() != "localhost" {
		t.Fatal("missing local callback")
	}
	callback.RawQuery = url.Values{"code": {"approved"}, "state": {authorize.Query().Get("state")}}.Encode()
	return callback
}

func checkLoginCallback(t *testing.T, callback *url.URL, status int) {
	t.Helper()
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, callback.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if status == http.StatusBadRequest {
		data, err := io.ReadAll(resp.Body)
		if err != nil || !strings.Contains(string(data), "Theora") {
			t.Fatalf("callback directions: %s, %v", data, err)
		}
	}
	if resp.StatusCode != status {
		t.Fatalf("callback: %d", resp.StatusCode)
	}
}
