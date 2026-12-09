package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

func subscriptionServer(t *testing.T) string {
	t.Helper()
	return testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/device/code":
			if r.Host != "auth.x.ai" {
				t.Error("unexpected device endpoint")
			}
			io.WriteString(w, `{"device_code":"device-private","user_code":"123456","verification_uri_complete":"https://auth.x.ai/device","expires_in":600,"interval":5}`)
		case "/v1/oauth/token":
			var body struct {
				Code     string
				Verifier string `json:"code_verifier"`
			}
			if r.Host != "platform.claude.com" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Code != "approved" || body.Verifier == "" {
				t.Error("unexpected login exchange")
				http.Error(w, "invalid", 400)
				return
			}
			io.WriteString(w, `{"access_token":"fixture-access","refresh_token":"fixture-refresh","expires_in":3600,"account":{"uuid":"member","email_address":"member@example.org"}}`)
		case "/repos/anthropics/claude-code/releases/latest":
			io.WriteString(w, `{"tag_name":"v2.1.300"}`)
		default:
			t.Errorf("unexpected login request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
}

func TestConsoleSubscriptionLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, subscriptionServer(t))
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
	checkFailedLoginDismissal(t, c, events)
	callback := startClaudeLogin(t, c)
	c.call("DELETE", "/api/accounts/login?failed=claude", nil, 200)
	checkLoginCallback(t, callback, http.StatusFound)
	accountSettingsEvent(t, events)
	raw = string(c.call("GET", "/api/accounts", nil, 200))
	if !strings.Contains(raw, `"email":"member@example.org"`) || !strings.Contains(raw, `"kind":"subscription"`) || strings.Contains(raw, `"login":{`) {
		t.Fatal("subscription login did not register the account")
	}
}

func checkFailedLoginDismissal(t *testing.T, c *testConsole, events <-chan consoleEvent) {
	t.Helper()
	denied := startClaudeLogin(t, c)
	query := denied.Query()
	query.Set("error", "access_denied")
	denied.RawQuery = query.Encode()
	checkLoginCallback(t, denied, http.StatusBadRequest)
	accountSettingsEvent(t, events)
	raw := string(c.call("GET", "/api/accounts", nil, 200))
	if !strings.Contains(raw, "access_denied") || strings.Contains(raw, `"logged_in":true`) {
		t.Fatal("failed login was not reported")
	}
	c.call("DELETE", "/api/accounts/login?failed=claude", nil, 200)
	accountSettingsEvent(t, events)
	cleared := c.call("GET", "/api/accounts", nil, 200)
	if strings.Contains(string(cleared), `"login":{`) {
		t.Fatalf("dismissed failure: %s", cleared)
	}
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
