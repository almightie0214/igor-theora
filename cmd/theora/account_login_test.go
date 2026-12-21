package main_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The console also notifies for its own background work, so wait for the state, not for one event.
func accountsAfterSettings(t *testing.T, c *testConsole, events consoleEvents, want func(string) bool) {
	t.Helper()
	for {
		nextEvent(t, events, "settings", "")
		if want(string(c.call("GET", "/api/accounts", nil, 200))) {
			return
		}
	}
}

func TestConsoleSubscriptionLogin(t *testing.T) {
	home, profile := testdir.Home(t)
	var refreshed, limited, success atomic.Int32
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "auth.openai.com" {
			subscriptionAuth(t, w, r, &refreshed)
			return
		}
		switch r.Host + r.URL.Path {
		case "registry.npmjs.org/@openai/codex/latest":
			if r.Header.Get("Authorization") != "" {
				t.Error("credential sent to registry")
			}
			io.WriteString(w, `{"version":"0.179.0"}`)
		case "chatgpt.com/backend-api/codex/models":
			if r.URL.Query().Get("client_version") != "0.179.0" {
				t.Error("client version")
			}
			io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
		case "chatgpt.com/backend-api/wham/usage":
			if r.Header.Get("Authorization") == "Bearer limited" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"rate_limit":{"primary_window":{"used_percent":15,"limit_window_seconds":18000}},"credits":{"balance":"12"}}`)
		case "chatgpt.com/backend-api/codex/responses":
			subscriptionReply(t, w, r, &limited, &success)
		default:
			t.Errorf("unexpected endpoint %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c := startConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	signInCodex(t, c, events)
	c.call("POST", "/api/accounts/refresh", nil, 200)
	accountWantQuota(t, c, "codex", "12")
	accountWantQuota(t, c, "codex-2", "12")
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "title.txt"), accountBook)
	path := c.createWithModel(repo, "Read title.txt", "full", modelTarget("codex", "chat"))
	c.waitReply(events, path, accountTitle)
	accountWantQuota(t, c, "codex-2", "9")
	if refreshed.Load() != 1 || success.Load() != 2 {
		t.Fatal(refreshed.Load(), success.Load())
	}
}

func signInCodex(t *testing.T, c *testConsole, events consoleEvents) {
	t.Helper()
	const endpoint = "/api/accounts/login"
	for _, provider := range []string{"openai", "claude", "anthropic", "xai", "codex-cli", "agy"} {
		c.call("POST", endpoint, wire{"provider": provider}, 400)
	}
	var view struct{ URL, Code string }
	start := func() *url.URL {
		raw := c.call("POST", endpoint, wire{"provider": "codex"}, 200)
		if json.Unmarshal(raw, &view) != nil {
			t.Fatal("login")
		}
		link, err := url.Parse(view.URL)
		if err != nil || link.Host != "auth.openai.com" || link.Query().Get("code_challenge") == "" {
			t.Fatal("authorization URL")
		}
		callback, err := url.Parse(link.Query().Get("redirect_uri"))
		if err != nil || callback.Host != "localhost:1455" {
			t.Fatal("callback")
		}
		callback.RawQuery = url.Values{"code": {"limited"}, "state": {link.Query().Get("state")}}.Encode()
		return callback
	}
	start()
	c.call("POST", endpoint, wire{"provider": "codex"}, 409)
	c.call("DELETE", endpoint, nil, 200)
	denied := start()
	denied.RawQuery = "state=wrong"
	checkLoginCallback(t, c, denied, 400)
	accountsAfterSettings(t, c, events, func(raw string) bool { return strings.Contains(raw, "콜백이 일치하지 않습니다") })
	checkLoginCallback(t, c, start(), 200)
	waitFor := func(id string) {
		accountsAfterSettings(t, c, events, func(raw string) bool {
			if strings.Contains(raw, "-secret") || strings.Contains(raw, "private") {
				t.Fatal("credential leak")
			}
			return strings.Contains(raw, id+"@example.org") && strings.Contains(raw, `"kind":"subscription"`) && !strings.Contains(raw, `"login":{`)
		})
	}
	waitFor("limited")
	raw := c.call("POST", endpoint, wire{"provider": "codex", "device": true}, 200)
	if json.Unmarshal(raw, &view) != nil || view.URL != "https://auth.openai.com/codex/device" || view.Code != "123456" || strings.Contains(string(raw), "private") {
		t.Fatal("device login")
	}
	waitFor("working")
}

func checkLoginCallback(t *testing.T, c *testConsole, callback *url.URL, status int) {
	t.Helper()
	client := http.Client{Transport: c, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, callback.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("callback: %s", responseDetail(resp))
	}
	if status == http.StatusBadRequest {
		data, err := io.ReadAll(resp.Body)
		if err != nil || !strings.Contains(string(data), "Theora") {
			t.Fatalf("callback directions: %s, %v", data, err)
		}
	}
}

func subscriptionAuth(t *testing.T, w http.ResponseWriter, r *http.Request, refreshed *atomic.Int32) {
	switch r.Host + r.URL.Path {
	case "auth.openai.com/api/accounts/deviceauth/usercode":
		io.WriteString(w, `{"device_auth_id":"private","user_code":"123456","interval":"1"}`)
	case "auth.openai.com/api/accounts/deviceauth/token":
		var data map[string]string
		if json.NewDecoder(r.Body).Decode(&data) != nil || data["device_auth_id"] != "private" || data["user_code"] != "123456" {
			t.Error("device credentials")
		}
		io.WriteString(w, `{"authorization_code":"working","code_verifier":"verifier"}`)
	case "auth.openai.com/oauth/token":
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			var data map[string]string
			if json.NewDecoder(r.Body).Decode(&data) != nil || data["grant_type"] != "refresh_token" || data["refresh_token"] != "limited-secret" {
				t.Error("refresh")
			}
			refreshed.Add(1)
			io.WriteString(w, `{"access_token":"renewed","refresh_token":"rotated","expires_in":3600}`)
			return
		}
		id := r.FormValue("code")
		if r.FormValue("code_verifier") == "" || id != "limited" && id != "working" {
			t.Error("authorization code")
		}
		payload, _ := json.Marshal(wire{"email": id + "@example.org", "https://api.openai.com/auth": wire{"chatgpt_account_id": id}})
		json.NewEncoder(w).Encode(wire{"access_token": id, "refresh_token": id + "-secret", "expires_in": 3600, "id_token": "e30." + base64.RawURLEncoding.EncodeToString(payload) + ".test"})
	}
}

func subscriptionReply(t *testing.T, w http.ResponseWriter, r *http.Request, limited, success *atomic.Int32) {
	if r.Header.Get("Originator") != "codex_cli_rs" || r.Header.Get("session_id") == "" {
		t.Error("missing subscription headers")
	}
	if r.Header.Get("ChatGPT-Account-ID") == "limited" {
		if r.Header.Get("Authorization") != "Bearer renewed" {
			t.Error("stale access token")
		}
		limited.Add(1)
		http.Error(w, `{"error":{"type":"usage_limit_reached"}}`, 429)
		return
	}
	if r.Header.Get("Authorization") != "Bearer working" || r.Header.Get("ChatGPT-Account-ID") != "working" || limited.Load() == 0 {
		t.Error("wrong account")
	}
	final := success.Add(1) > 1
	if final && r.Header.Get("x-codex-turn-state") != "sticky" {
		t.Error("missing routing token")
	}
	w.Header().Set("x-codex-turn-state", "sticky")
	w.Header().Set("x-codex-credits-balance", "9")
	accountResponses(t, w, r, final)
}
