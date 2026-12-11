package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type mcpListRow struct {
	Name   string
	Env    map[string]string
	State  string
	Count  *int
	Detail string
}

// summary is what a person reads in a row: its state, tool count and detail.
func (r mcpListRow) summary() string {
	count := "-"
	if r.Count != nil {
		count = fmt.Sprint(*r.Count)
	}
	return strings.TrimSpace(r.State + " " + count + " " + r.Detail)
}

func (c *testConsole) mcpRows() map[string]mcpListRow {
	c.t.Helper()
	var list struct{ Servers []mcpListRow }
	c.get("/api/mcp", &list)
	rows := map[string]mcpListRow{}
	for _, r := range list.Servers {
		rows[r.Name] = r
	}
	return rows
}

type mcpTestResult struct {
	State  string
	Tools  []string
	Stderr []string
	Error  string
}

func (c *testConsole) mcpTest(server map[string]any) mcpTestResult {
	c.t.Helper()
	var res mcpTestResult
	if err := json.Unmarshal(c.call("POST", "/api/mcp/test", server, 200), &res); err != nil {
		c.t.Fatal(err)
	}
	return res
}

func readMCPFile(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	var file struct{ Servers map[string]map[string]any }
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &file) != nil {
		t.Fatalf("mcp.json: %s: %v", data, err)
	}
	return file.Servers
}

// Behavior M1: the MCP settings add, edit and remove servers in mcp.json;
// tests and pasted previews save nothing, and a broken entry stays visible beside the rest.
func TestConsoleMCPSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	path := filepath.Join(profile, ".theora", "secrets", "mcp.json")
	testdir.Write(t, path, `{"servers":{"broken":{"comand":["uvx"]}}}`)
	desk := testdir.Server(t, deskRPC(t, make(chan string, 8)))
	c := startConsole(t, home, profile, "")

	if res := c.mcpTest(map[string]any{"name": "desk", "url": desk}); fmt.Sprint(res.State, res.Tools) != "ok[lookup reserve]" {
		t.Fatalf("desk test: %+v", res)
	}
	failed := c.mcpTest(map[string]any{"name": "bad", "command": []string{"node", "-e", "console.error('cannot start: missing key'); process.exit(3)"}})
	if failed.State != "fail" || !slices.Contains(failed.Stderr, "cannot start: missing key") {
		t.Fatalf("failing command: %+v", failed)
	}
	if servers := readMCPFile(t, path); len(servers) != 1 {
		t.Fatalf("a test saved a server: %v", servers)
	}

	if body := c.call("PUT", "/api/mcp/remote", map[string]any{"url": "http://example.com/mcp"}, 400); !strings.Contains(string(body), "127.0.0.1 · ::1 · localhost") {
		t.Fatalf("plain http accepted: %s", body)
	}
	c.call("PUT", "/api/mcp/desk", map[string]any{"url": desk, "tools": []string{"lookup"}}, 200)
	c.call("PUT", "/api/mcp/gh", map[string]any{"command": []string{"npx", "server-github"}, "env": map[string]string{"GH_TOKEN": "secret-1"}}, 200)
	c.call("PUT", "/api/mcp/desk", map[string]any{"url": desk}, 409)
	if raw := c.call("GET", "/api/mcp", nil, 200); strings.Contains(string(raw), "secret-1") {
		t.Fatalf("list shows a credential: %s", raw)
	}
	rows := c.mcpRows()
	if r := rows["desk"]; r.summary() != "ok 1" {
		t.Fatalf("desk row: %+v", r)
	}
	if r := rows["gh"]; fmt.Sprint(r.summary(), r.Env) != "idle -map[GH_TOKEN:••••]" {
		t.Fatalf("gh row: %+v", r)
	}
	if r := rows["broken"]; r.summary() != "err - mcp.json 1번째 항목 · 알 수 없는 칸 comand · command 또는 url이 있어야 함" {
		t.Fatalf("broken row: %+v", r)
	}

	c.call("PUT", "/api/mcp/github", map[string]any{"from": "gh", "command": []string{"npx", "server-github"},
		"env": map[string]string{"GH_TOKEN": "••••", "GH_HOST": "example.com"}}, 200)
	servers := readMCPFile(t, path)
	if got := fmt.Sprint(slices.Sorted(maps.Keys(servers)), servers["github"]["env"]); got != "[broken desk github] map[GH_HOST:example.com GH_TOKEN:secret-1]" {
		t.Fatalf("edit: %v", servers)
	}

	var preview struct {
		Servers []struct {
			Name, Problem string
			Server        struct{ URL string }
		}
	}
	pasted := `{"mcpServers":{"linear":{"type":"http","url":"https://mcp.linear.app/mcp"},"github":{"command":"npx","args":["x"]},"notes":{"type":"http"}}}`
	if err := json.Unmarshal(c.call("POST", "/api/mcp/import", map[string]string{"text": pasted}, 200), &preview); err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, s := range preview.Servers {
		got += fmt.Sprintf("%s(%s%s) ", s.Name, s.Server.URL, s.Problem)
	}
	if got != "linear(https://mcp.linear.app/mcp) github(이름 겹침) notes(url 없음) " {
		t.Fatalf("preview: %+v", preview)
	}
	c.call("POST", "/api/mcp/import", map[string]string{"text": "{"}, 400)

	c.call("DELETE", "/api/mcp/desk", nil, 200)
	c.call("DELETE", "/api/mcp/broken", nil, 200)
	if servers := readMCPFile(t, path); fmt.Sprint(slices.Sorted(maps.Keys(servers))) != "[github]" {
		t.Fatalf("after delete: %v", servers)
	}
}

// fakeAuthDesk serves the desk behind OAuth: protected resource and authorization server
// metadata, client registration, an authorization page that redirects at once, and tokens.
func fakeAuthDesk(t *testing.T, refuseRefresh bool) string {
	var base string
	var registered url.Values
	desk := deskRPC(t, make(chan string, 8))
	base = testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(v)
		}
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			answer(map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}})
		case "/.well-known/oauth-authorization-server":
			answer(map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
				"registration_endpoint": base + "/register", "code_challenge_methods_supported": []string{"S256"}, "response_types_supported": []string{"code"}})
		case "/register":
			var meta map[string]any
			json.NewDecoder(r.Body).Decode(&meta)
			meta["client_id"] = "theora-client"
			w.WriteHeader(201)
			answer(meta)
		case "/authorize":
			registered = r.URL.Query()
			if registered.Get("client_id") != "theora-client" || registered.Get("code_challenge") == "" {
				http.Error(w, "bad authorization request", 400)
				return
			}
			http.Redirect(w, r, registered.Get("redirect_uri")+"?code=code-1&state="+url.QueryEscape(registered.Get("state")), http.StatusFound)
		case "/token":
			r.ParseForm()
			if r.Form.Get("grant_type") == "refresh_token" && refuseRefresh || r.Form.Get("grant_type") == "authorization_code" && (r.Form.Get("code") != "code-1" || r.Form.Get("code_verifier") == "") {
				w.WriteHeader(400)
				answer(map[string]string{"error": "invalid_grant"})
				return
			}
			answer(map[string]any{"access_token": "access-1", "token_type": "Bearer", "refresh_token": "refresh-1", "expires_in": 3600})
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp"`)
				w.WriteHeader(401)
				return
			}
			desk(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	return base + "/mcp"
}

// Behavior M2: a server that asks for OAuth shows a login; logging in from the console saves
// the token, a refused refresh asks for a new login, and removing the server removes the token.
func TestConsoleMCPLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	server := fakeAuthDesk(t, true)
	c := startConsole(t, home, profile, "")
	c.call("PUT", "/api/mcp/desk", map[string]any{"url": server}, 200)
	if res := c.mcpTest(map[string]any{"name": "desk", "url": server}); res.State != "login" {
		t.Fatalf("test before login: %+v", res)
	}
	if r := c.mcpRows()["desk"]; r.State != "login" {
		t.Fatalf("row before login: %+v", r)
	}
	var login struct{ URL string }
	if err := json.Unmarshal(c.call("POST", "/api/mcp/desk/login", map[string]any{}, 200), &login); err != nil || login.URL == "" {
		t.Fatalf("login: %+v %v", login, err)
	}
	// The browser follows the authorization page back to the console without its cookie.
	res, err := (&http.Client{Timeout: time.Minute}).Get(login.URL)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "로그인됨") {
		t.Fatalf("callback: %d %s", res.StatusCode, page)
	}
	tokens := filepath.Join(profile, ".theora", "secrets", "mcp-oauth", "desk.json")
	if data, err := os.ReadFile(tokens); err != nil || !strings.Contains(string(data), "access-1") {
		t.Fatalf("saved login: %s %v", data, err)
	}
	if r := c.mcpRows()["desk"]; r.summary() != "in 2" {
		t.Fatalf("row after login: %+v", r)
	}

	// An expired token whose refresh the server refuses needs a new login.
	var saved map[string]any
	data, _ := os.ReadFile(tokens)
	json.Unmarshal(data, &saved)
	saved["token"].(map[string]any)["expiry"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	testdir.WriteJSON(t, tokens, saved)
	if res := c.mcpTest(map[string]any{"name": "desk", "from": "desk", "url": server}); res.State != "relogin" {
		t.Fatalf("refused refresh: %+v", res)
	}
	if r := c.mcpRows()["desk"]; r.State != "relogin" {
		t.Fatalf("row after refused refresh: %+v", r)
	}

	c.call("DELETE", "/api/mcp/desk", nil, 200)
	if _, err := os.Stat(filepath.Dir(tokens)); !os.IsNotExist(err) {
		t.Fatalf("login left after delete: %v", err)
	}
}

// Behavior M3: a server added, edited and removed in the MCP settings changes the tools of the next conversation.
func TestSRTChatMCPSettings(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	desk := testdir.Server(t, deskRPC(t, make(chan string, 8)))
	repo := projectRepo(t) // removed after the console stops
	offered := func(lookup, reserve bool) testdir.Answer {
		return testdir.Check(testdir.Text("Ready."), func(q codex.Request) {
			if testdir.HasTool(q, "mcp__desk__lookup") != lookup || testdir.HasTool(q, "mcp__desk__reserve") != reserve {
				t.Errorf("desk tools offered: lookup %v reserve %v, want %v %v", testdir.HasTool(q, "mcp__desk__lookup"), testdir.HasTool(q, "mcp__desk__reserve"), lookup, reserve)
			}
		})
	}
	c := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Steps(offered(true, false), offered(true, true), offered(false, false))))
	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	path := filepath.Join(profile, ".theora", "secrets", "mcp.json")
	for i, change := range []func(){
		func() { c.call("PUT", "/api/mcp/desk", map[string]any{"url": desk, "tools": []string{"lookup"}}, 200) },
		func() { c.call("PUT", "/api/mcp/desk", map[string]any{"from": "desk", "url": desk}, 200) },
		func() { c.call("DELETE", "/api/mcp/desk", nil, 200) },
	} {
		change()
		if servers := readMCPFile(t, path); (servers["desk"] != nil) != (i < 2) || i == 0 && servers["desk"]["tools"] == nil || i == 1 && servers["desk"]["tools"] != nil {
			t.Fatalf("mcp.json after change %d: %v", i, servers)
		}
		question := fmt.Sprintf("Hello %d", i)
		s.path = c.createConversation(repo, question)
		s.chatFinish(question)
	}
}
