package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A Claude Console login reads the balance of the API keys in its organizations, and failures name what to do.
func TestAnthropicConsoleBalance(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	orgs := map[string]string{"key-a": "org-a", "key-b": "org-b", "key-c": "org-c"}
	var expired atomic.Bool
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		session, _ := r.Cookie("sessionKey")
		value := ""
		if session != nil {
			value = session.Value
		}
		invalid := func() {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"details":{"error_code":"account_session_invalid"},"message":"Invalid authorization","type":"permission_error"},"type":"error"}`)
		}
		switch r.Host + r.URL.Path {
		case "api.anthropic.com/v1/models":
			w.Header().Set("anthropic-organization-id", orgs[r.Header.Get("x-api-key")])
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000}]}`)
		case "platform.claude.com/api/organizations":
			switch value {
			case "sess-1":
				io.WriteString(w, `[{"uuid":"org-a","name":"Team A","capabilities":["api"]},{"uuid":"chat-1","name":"Chat","capabilities":["chat"]}]`)
			case "sess-2":
				io.WriteString(w, `[{"uuid":"org-b","name":"Team B","capabilities":["api","chat"]}]`)
			case "sess-chat":
				io.WriteString(w, `[{"uuid":"chat-2","name":"Chat only","capabilities":["chat"]}]`)
			default:
				invalid()
			}
		case "platform.claude.com/api/organizations/org-a/prepaid/credits":
			if value != "sess-1" {
				t.Error("org-a balance read with", value)
			}
			io.WriteString(w, `{"amount":1234}`)
		case "platform.claude.com/api/organizations/org-b/prepaid/credits":
			if value != "sess-2" || expired.Load() {
				invalid()
				return
			}
			io.WriteString(w, `{"amount":50000,"balance":{"credits":{"exponent":4}}}`)
		default:
			t.Errorf("unexpected endpoint %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c := startConsole(t, home, profile, server)
	for _, key := range []string{"key-a", "key-b", "key-c"} {
		c.call("POST", "/api/accounts", wire{"provider": "anthropic", "key": key}, 200)
	}
	refresh := func() map[string]string { return refreshErrors(t, c) }
	// Without a console login an API key has no balance and nothing failed.
	if failures := refresh(); len(failures) != 0 {
		t.Fatal(failures)
	}
	accountWantQuota(t, c, "anthropic", "")

	for session, want := range map[string]string{"sess-bad": "콘솔 로그인을 다시 하세요", "sess-chat": "API 조직이 없습니다", " ": "sessionKey"} {
		if body := string(c.call("POST", "/api/accounts/console", wire{"session_key": session}, 400)); !strings.Contains(body, want) {
			t.Fatal(session, body)
		}
	}
	// A value copied with the cookie name still registers.
	c.call("POST", "/api/accounts/console", wire{"session_key": " sessionKey=sess-1 "}, 200)
	c.call("POST", "/api/accounts/console", wire{"session_key": "sess-2"}, 200)
	logins := consoleLogins(t, c)
	if len(logins) != 2 || logins[0].Organizations[0].Name != "Team A" || len(logins[0].Organizations) != 1 || logins[1].Organizations[0].UUID != "org-b" {
		t.Fatal(logins)
	}
	if raw := string(c.call("GET", "/api/accounts", nil, 200)); strings.Contains(raw, "sess-") {
		t.Fatal("the account list exposes a console session", raw)
	}

	failures := refresh()
	if len(failures) != 1 || !strings.Contains(failures["anthropic-3"], "연결된 Claude Console 로그인이 없습니다") {
		t.Fatal(failures)
	}
	accountWantQuota(t, c, "anthropic", "$12.34")
	accountWantQuota(t, c, "anthropic-2", "$5.00")
	var list struct {
		Accounts []struct {
			Account        string
			OrganizationID string `json:"organization_id"`
		}
	}
	c.get("/api/accounts", &list)
	want := map[string]string{"anthropic": "org-a", "anthropic-2": "org-b", "anthropic-3": "org-c"}
	for _, a := range list.Accounts {
		if a.OrganizationID != want[a.Account] {
			t.Fatal(a)
		}
		delete(want, a.Account)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	checkConsoleRelogin(t, c, logins, &expired)
}

// checkConsoleRelogin expires the second login, logs the first in again, and removes the second.
func checkConsoleRelogin(t *testing.T, c *testConsole, logins []consoleLoginView, expired *atomic.Bool) {
	t.Helper()
	// An expired session keeps the last balance and asks for a new login.
	expired.Store(true)
	if failures := refreshErrors(t, c); !strings.Contains(failures["anthropic-2"], "콘솔 로그인을 다시 하세요") {
		t.Fatal(failures)
	}
	accountWantQuota(t, c, "anthropic-2", "$5.00")

	// Logging in again for an organization replaces the earlier login.
	c.call("POST", "/api/accounts/console", wire{"session_key": "sess-1"}, 200)
	if again := consoleLogins(t, c); len(again) != 2 || again[1].ID == logins[0].ID || again[0].ID != logins[1].ID {
		t.Fatal(again)
	}
	c.call("DELETE", "/api/accounts/console/"+logins[1].ID, nil, 200)
	c.call("DELETE", "/api/accounts/console/"+logins[1].ID, nil, 404)
	if failures := refreshErrors(t, c); !strings.Contains(failures["anthropic-2"], "연결된 Claude Console 로그인이 없습니다") {
		t.Fatal(failures)
	}
}

func refreshErrors(t *testing.T, c *testConsole) map[string]string {
	t.Helper()
	var result struct{ Errors map[string]string }
	if err := json.Unmarshal(c.call("POST", "/api/accounts/refresh", nil, 200), &result); err != nil {
		t.Fatal(err)
	}
	return result.Errors
}

type consoleLoginView struct {
	ID            string
	Organizations []struct{ UUID, Name string }
}

func consoleLogins(t *testing.T, c *testConsole) []consoleLoginView {
	t.Helper()
	var list struct{ Consoles []consoleLoginView }
	c.get("/api/accounts", &list)
	return list.Consoles
}
