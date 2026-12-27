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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type mcpListRow struct {
	GitHub    string
	ReadOnly  bool `json:"read_only"`
	Name      string
	Env       map[string]string
	On        bool
	State     string
	Detail    string
	Offers    []mcpOffer
	Available []mcpOffer
	Tools     []string
}

type mcpOffer struct{ Name string }

// summary is what a person reads in a row: its state, tool count and detail.
func (r mcpListRow) summary() string {
	count := "-"
	if r.Offers != nil {
		count = fmt.Sprint(len(r.Offers))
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
	Tools  []mcpOffer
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

// pasted reads the preview of pasted servers: each with its address and what keeps it out.
func (c *testConsole) pasted(text string) (said string) {
	c.t.Helper()
	var preview struct {
		Servers []struct {
			Name, Problem string
			Server        struct{ URL string }
		}
	}
	if err := json.Unmarshal(c.call("POST", "/api/mcp/import", map[string]string{"text": text}, 200), &preview); err != nil {
		c.t.Fatal(err)
	}
	for _, s := range preview.Servers {
		said += fmt.Sprintf("%s(%s%s) ", s.Name, s.Server.URL, s.Problem)
	}
	return said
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
	c.waitCleanup()

	if res := c.mcpTest(map[string]any{"name": "desk", "url": desk}); fmt.Sprint(res.State, res.Tools) != "ok[{lookup} {reserve}]" {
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
	// A row tested with its own settings shows the result; a test of other settings under its name does not.
	c.rowTest("desk", desk)
	c.mcpTest(map[string]any{"name": "desk", "url": desk + "/other"})
	rows := c.mcpRows()
	if r := rows["desk"]; r.summary() != "ok 1" || len(r.Available) != 2 {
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

	pasted := `{"mcpServers":{"linear":{"type":"http","url":"https://mcp.linear.app/mcp"},"github":{"command":"npx","args":["x"]},"notes":{"type":"http"}}}`
	if got := c.pasted(pasted); got != "linear(https://mcp.linear.app/mcp) github(이름 겹침) notes(url 없음) " {
		t.Fatalf("preview: %s", got)
	}
	c.call("POST", "/api/mcp/import", map[string]string{"text": "{"}, 400)

	c.expectServersOff(profile, path)
	c.call("DELETE", "/api/mcp/desk", nil, 200)
	c.call("DELETE", "/api/mcp/broken", nil, 200)
	if servers := readMCPFile(t, path); fmt.Sprint(slices.Sorted(maps.Keys(servers))) != "[github]" {
		t.Fatalf("after delete: %v", servers)
	}
}

// expectServersOff brings a server in from another tool.
func (c *testConsole) expectServersOff(profile, path string) {
	t := c.t
	t.Helper()
	// A server of another tool comes in with its keys, turned off until the person has seen its command.
	testdir.Write(t, filepath.Join(profile, ".claude.json"), `{"mcpServers":{"figma":{"command":"npx","args":["figma-mcp","secret 3"],"env":{"FIGMA_KEY":"secret-2"}}}}`)
	c.call("POST", "/api/mcp/external", map[string]any{"tool": "Claude Code", "names": []string{"figma"}}, 200)
	if r, s := c.mcpRows()["figma"], readMCPFile(t, path)["figma"]; r.On || fmt.Sprint(s["env"]) != "map[FIGMA_KEY:secret-2]" {
		t.Fatalf("server of another tool: %+v, saved %v", r, s)
	}
	c.call("PUT", "/api/mcp/figma/on", map[string]any{"on": true}, 200)
	file := c.expectNoSecrets()
	c.call("DELETE", "/api/mcp/figma", nil, 200)
	c.expectImport(path, file)
}

// expectNoSecrets gives the file of settings for another computer. Neither it nor the report has what may hold a key.
func (c *testConsole) expectNoSecrets() string {
	c.t.Helper()
	failing := map[string]any{"name": "failing", "from": "failing", "command": []string{"node", "-e", "console.error('secret 4'); process.exit(3)"}}
	c.call("PUT", "/api/mcp/failing", map[string]any{"command": failing["command"]}, 200)
	c.mcpTest(failing)
	c.call("PUT", "/api/mcp/wiki", map[string]any{"url": "https://wiki.example.com/secret-5/mcp?secret=6"}, 200)
	c.call("PUT", "/api/settings/providers", map[string]any{"custom_providers": []any{map[string]any{"id": "acp:whole", "command": "my-agent --key secret-7"}}}, 200)
	c.call("PUT", "/api/mcp/pieces", map[string]any{"command": []string{"npx"}, "env": map[string]string{"KEY": "-----BEGIN KEY-----", "secret/8+": ""}}, 400)
	file := string(c.call("GET", "/api/settings/moved", nil, 200))
	if report := string(c.call("GET", "/api/report", nil, 200)); strings.Contains(file+report, "secret") ||
		!strings.Contains(file, "figma-mcp") || !strings.Contains(file, "https://wiki.example.com") || !strings.Contains(file, "acp:whole") || !strings.Contains(report, "failing 연결 실패") || !strings.Contains(report, "Theora: 소스에서 빌드함") {
		c.t.Fatalf("the settings to move or the report hold a secret: %s %s", file, report)
	}
	c.call("DELETE", "/api/mcp/wiki", nil, 200)
	c.call("DELETE", "/api/mcp/failing", nil, 200)
	c.call("PUT", "/api/settings/providers", map[string]any{"custom_providers": []any{}}, 200)
	return file
}

// expectImport brings in the settings of another computer, with a server that was on there, and takes them back.
func (c *testConsole) expectImport(path, file string) {
	t := c.t
	t.Helper()
	c.call("PUT", "/api/settings/console", map[string]any{"rows": []string{"line"}}, 200)
	file = strings.NewReplacer(`"rows":[]`, `"rows":["stat"]`, `"theme":"system"`, `"theme":"dark"`).Replace(file)
	price := `{"date":"2026-12-01","input":"1","cached_input":"1","cache_write":"1","output":"1"}`
	file = strings.Replace(file, `{`, `{"prices":{"openai/m":`+price+`,"openai/n":`+price+`},`, 1)
	var brought struct {
		Done   int
		Import string
	}
	if err := json.Unmarshal(c.call("POST", "/api/settings/moved", map[string]any{"text": file, "take": []string{"console", "mcp:figma", "price:openai/m", "price:openai/n"}}, 200), &brought); err != nil {
		t.Fatal(err)
	}
	if r, s := c.mcpRows()["figma"], readMCPFile(t, path)["figma"]; r.On || fmt.Sprint(s["env"]) != "map[FIGMA_KEY:]" || brought.Done != 4 {
		t.Fatalf("settings of another computer: %+v, server %+v, saved %v", brought, r, s)
	}
	// What the person wrote since then is not taken back with the rest.
	c.call("PUT", "/api/mcp/figma", map[string]any{"from": "figma", "command": []string{"npx"}, "env": map[string]string{"FIGMA_KEY": "mine"}}, 200)
	c.call("PUT", "/api/settings/prices", map[string]any{"provider": "openai", "model": "m", "price": map[string]string{"input": "7", "cached_input": "1", "cache_write": "1", "output": "1"}}, 200)
	c.call("POST", "/api/settings/moved", map[string]any{"text": file, "take": []string{}}, 200) // It puts nothing in, so the way back stays.
	left := string(c.call("POST", "/api/settings/moved/return", map[string]any{"import": brought.Import}, 200))
	now := string(c.call("GET", "/api/settings/moved", nil, 200))
	if s := readMCPFile(t, path)["figma"]; fmt.Sprint(s["env"]) != "map[FIGMA_KEY:mine]" || !strings.Contains(now, `"input":"7"`) || strings.Contains(now, "openai/n") || !strings.Contains(now, `"rows":["line"]`) ||
		!strings.Contains(left, "figma") || !strings.Contains(left, "openai/m") {
		t.Fatalf("after taking the import back: figma %v, settings %s, left %s", s, now, left)
	}
	c.call("DELETE", "/api/mcp/figma", nil, 200)
}

// authDesk serves the desk behind OAuth: protected resource and authorization server metadata,
// client registration, an authorization page that redirects at once, and tokens. The MCP endpoint
// takes only the access token in accept. A refresh gets the refusal status, or the next token when it is 0.
type authDesk struct {
	t         *testing.T
	url, base string
	desk      http.HandlerFunc
	mu        sync.Mutex
	accept    string
	refusal   int
	refreshes int
	// rejected runs once when the MCP endpoint turns a token down; sent lists the tokens it was sent.
	rejected func()
	sent     []string
}

func newAuthDesk(t *testing.T) *authDesk {
	d := &authDesk{t: t, desk: deskRPC(t, make(chan string, 8)), accept: "access-1"}
	d.base = testdir.Server(t, d.serve)
	d.url = d.base + "/mcp"
	return d
}

func (d *authDesk) set(change func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change()
}

func (d *authDesk) answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (d *authDesk) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/oauth-protected-resource/mcp":
		d.answer(w, 200, map[string]any{"resource": d.url, "authorization_servers": []string{d.base}})
	case "/.well-known/oauth-authorization-server":
		d.answer(w, 200, map[string]any{"issuer": d.base, "authorization_endpoint": d.base + "/authorize", "token_endpoint": d.base + "/token",
			"registration_endpoint": d.base + "/register", "code_challenge_methods_supported": []string{"S256"}, "response_types_supported": []string{"code"}})
	case "/register":
		var meta map[string]any
		json.NewDecoder(r.Body).Decode(&meta)
		meta["client_id"] = "theora-client"
		d.answer(w, 201, meta)
	case "/authorize":
		q := r.URL.Query()
		if q.Get("client_id") != "theora-client" || q.Get("code_challenge") == "" {
			http.Error(w, "bad authorization request", 400)
			return
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?code=code-1&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	case "/token":
		d.token(w, r)
	case "/mcp":
		d.mcp(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (d *authDesk) token(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 1
	switch {
	case r.Form.Get("grant_type") == "authorization_code" && (r.Form.Get("code") != "code-1" || r.Form.Get("code_verifier") == ""):
		d.answer(w, 400, map[string]string{"error": "invalid_grant"})
		return
	case r.Form.Get("grant_type") == "refresh_token" && d.refusal != 0:
		d.answer(w, d.refusal, map[string]string{"error": map[bool]string{true: "invalid_grant", false: "temporarily_unavailable"}[d.refusal == 400]})
		return
	case r.Form.Get("grant_type") == "refresh_token":
		d.refreshes++
		n = d.refreshes + 1
	}
	d.answer(w, 200, map[string]any{"access_token": fmt.Sprint("access-", n), "token_type": "Bearer", "refresh_token": fmt.Sprint("refresh-", n), "expires_in": 3600})
}

func (d *authDesk) mcp(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	sent := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	d.sent = append(d.sent, sent)
	ok, rejected := sent == d.accept, d.rejected
	if !ok {
		d.rejected = nil
	}
	d.mu.Unlock()
	if ok {
		d.desk(w, r)
		return
	}
	if rejected != nil {
		rejected()
	}
	w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+d.base+`/.well-known/oauth-protected-resource/mcp"`)
	w.WriteHeader(401)
}

// mcpLogin logs a saved server in the way a browser does: the authorization page redirects to the
// console's callback, which arrives without the console cookie.
func (c *testConsole) mcpLogin(name string) string {
	c.t.Helper()
	var login struct{ URL string }
	if err := json.Unmarshal(c.call("POST", "/api/mcp/"+name+"/login", map[string]any{}, 200), &login); err != nil || login.URL == "" {
		c.t.Fatalf("login: %+v %v", login, err)
	}
	if status, page := c.callback(login.URL); status != 200 || !strings.Contains(page, "로그인됨") {
		c.t.Fatalf("callback: %d %s", status, page)
	}
	return login.URL
}

func (c *testConsole) callback(link string) (int, string) {
	c.t.Helper()
	res, err := (&http.Client{Transport: c}).Get(link)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	page, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return res.StatusCode, string(page)
}

// rowTest tests a saved row the way its play button does.
func (c *testConsole) rowTest(name, address string) string {
	return c.mcpTest(map[string]any{"name": name, "from": name, "url": address}).State
}

// expectState fails unless the saved row shows the state.
func (c *testConsole) expectState(name, want string) {
	c.t.Helper()
	if r := c.mcpRows()[name]; r.State != want {
		c.t.Fatalf("row %s: %+v, want %s", name, r, want)
	}
}

// expectRowTest presses the row's play button and fails unless the test and then the row show the state.
func (c *testConsole) expectRowTest(name, address, want string) {
	c.t.Helper()
	if state := c.rowTest(name, address); state != want {
		c.t.Fatalf("test %s: %s, want %s", name, state, want)
	}
	c.expectState(name, want)
}

// expectNoLogin fails unless the callback finds no pending login for the link's state.
func (c *testConsole) expectNoLogin(link string) {
	c.t.Helper()
	if status, page := c.callback(link); status != 404 {
		c.t.Fatalf("callback without a pending login: %d %s", status, page)
	}
}

// saveToken changes the saved login's token as another process sharing the profile would.
func saveToken(t *testing.T, path string, change func(token map[string]any)) {
	t.Helper()
	var saved map[string]any
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &saved) != nil {
		t.Fatalf("saved login: %s %v", data, err)
	}
	change(saved["token"].(map[string]any))
	testdir.WriteJSON(t, path, saved)
}

// Behavior M2: a server that asks for OAuth shows a login; logging in from the console saves the
// token for that address only. A rejected token is replaced by a newer saved one or refreshed once,
// a refresh the authorization server fails to answer keeps the login, a refused one asks for a new
// login, and removing the server removes the token.
func TestConsoleMCPLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	desk, other := newAuthDesk(t), newAuthDesk(t)
	c := startConsole(t, home, profile, "")
	c.waitCleanup()
	var brought struct{ Import string }
	json.Unmarshal(c.call("POST", "/api/settings/moved", map[string]any{"text": `{"theora_settings":1,"mcp":{"desk":{"url":"` + desk.url + `"}}}`, "take": []string{"mcp:desk"}}, 200), &brought)
	c.expectRowTest("desk", desk.url, "login")

	// A login waits for the person without a limit, and a cancel or a new login replaces the wait.
	var pending struct{ URL string }
	json.Unmarshal(c.call("POST", "/api/mcp/desk/login", map[string]any{}, 200), &pending)
	c.expectState("desk", "logging")
	c.call("DELETE", "/api/mcp/desk/login", nil, 200)
	c.expectState("desk", "login")
	c.expectNoLogin(pending.URL)
	c.expectNoLogin(c.base + "/mcp/oauth/callback?code=code-1&state=guess")

	link := c.mcpLogin("desk")
	// The server came in with settings of another computer, and taking them back leaves it once someone logged in.
	c.call("POST", "/api/settings/moved/return", map[string]any{"import": brought.Import}, 200)
	c.call("PUT", "/api/mcp/desk/on", map[string]any{"on": true}, 200)
	tokens := filepath.Join(profile, ".theora", "secrets", "mcp-oauth", "desk.json")
	if data, err := os.ReadFile(tokens); err != nil || !strings.Contains(string(data), "access-1") || !strings.Contains(string(data), desk.url) {
		t.Fatalf("saved login: %s %v", data, err)
	}
	if r := c.mcpRows()["desk"]; r.summary() != "ok 2" {
		t.Fatalf("row after login: %+v", r)
	}
	c.expectNoLogin(link)

	// Another process saved a newer token while this one sent the old: the newer one is used as it is.
	desk.set(func() {
		desk.accept = "access-9"
		desk.rejected = func() {
			saveToken(t, tokens, func(token map[string]any) { token["access_token"], token["refresh_token"] = "access-9", "refresh-9" })
		}
	})
	// The server turns down an unexpired token: the login refreshes once and sends the new token.
	if got := fmt.Sprint(c.rowTest("desk", desk.url), desk.refreshes); got != "ok0" {
		t.Fatalf("token saved by another process: %s", got)
	}
	desk.set(func() { desk.accept = "access-2" })
	if got := fmt.Sprint(c.rowTest("desk", desk.url), desk.refreshes); got != "ok1" {
		t.Fatalf("rejected token: %s", got)
	}

	// The address changed outside the console: the login stays with the address it was made for.
	path := filepath.Join(profile, ".theora", "secrets", "mcp.json")
	testdir.Write(t, path, `{"servers":{"desk":{"url":"`+other.url+`"}}}`)
	if state := c.rowTest("desk", other.url); state != "login" || slices.Contains(other.sent, "access-2") {
		t.Fatalf("other address: %s, sent %v", state, other.sent)
	}
	testdir.Write(t, path, `{"servers":{"desk":{"url":"`+desk.url+`"}}}`)
	c.expectState("desk", "in")

	// A refresh the token endpoint fails to answer keeps the login; a refused one ends it.
	saveToken(t, tokens, func(token map[string]any) { token["expiry"] = time.Now().Add(-time.Hour).Format(time.RFC3339) })
	desk.set(func() { desk.refusal = 503 })
	c.expectRowTest("desk", desk.url, "fail")
	desk.set(func() { desk.refusal = 400 })
	c.expectRowTest("desk", desk.url, "relogin")

	// A login pending while the server is renamed never lands under the old name.
	desk.set(func() { desk.refusal, desk.accept = 0, "access-1" })
	json.Unmarshal(c.call("POST", "/api/mcp/desk/login", map[string]any{}, 200), &pending)
	c.call("PUT", "/api/mcp/vault", map[string]any{"from": "desk", "url": desk.url}, 200)
	c.callback(pending.URL)
	if _, err := os.Stat(tokens); !os.IsNotExist(err) {
		t.Fatalf("a stopped login saved under the old name: %v", err)
	}
	c.call("DELETE", "/api/mcp/vault", nil, 200)
	if _, err := os.Stat(filepath.Dir(tokens)); !os.IsNotExist(err) {
		t.Fatalf("login left after delete: %v", err)
	}
}

func planningChat(t *testing.T, c *testConsole, repo, word string) string {
	t.Helper()
	c.listChatModels("openai")
	var made struct{ ID string }
	if err := json.Unmarshal(c.call("POST", "/api/conversations", wire{"project": repo, "model": modelTarget("openai", "chat"), "planning": true, "text": word}, 200), &made); err != nil {
		t.Fatal(err)
	}
	return "/api/conversations/" + made.ID
}

// GitHub may offer different tools after a permission change even though the server setting is unchanged.
func checkGitHubTools(t *testing.T, repo string) {
	t.Helper()
	home, profile := configuredHome(t)
	var writes atomic.Bool
	tools := []string{"list_pull_requests", "create_pull_request", "merge_pull_request"}
	cmd := mcpCommand(t, "github-mcp-server.mjs", func(w http.ResponseWriter, r *http.Request) {
		offers := tools[:1]
		if writes.Load() {
			offers = tools
		}
		mcpRPC(t, offers, func(name string, _ map[string]any) (string, bool) {
			t.Errorf("unexpected call %s", name)
			return "", true
		})(w, r)
	})
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	c.waitCleanup()
	entry := wire{"name": "github", "from": "github", "command": cmd}
	c.call("PUT", "/api/mcp/github", wire{"url": "https://api.githubcopilot.com/mcp/readonly"}, 200)
	if row := c.mcpRows()["github"]; row.GitHub != "github.com" || !row.ReadOnly {
		t.Fatalf("read-only server: %+v", row)
	}
	c.call("PUT", "/api/mcp/github", wire{"from": "github", "command": cmd}, 200)
	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	s.path = planningChat(t, c, repo, "Plan")
	check := func(word string, count int) {
		t.Helper()
		q := receive(t, provider, s.events, word)
		for i, tool := range tools {
			if testdir.HasTool(q.input, "mcp__github__"+tool) != (i < count) {
				t.Errorf("%s: wrong availability of %s", word, tool)
			}
		}
		q.reply <- testdir.Text("Ready.")
		s.chatFinish(word)
	}
	initial := receive(t, provider, s.events, "plan")
	if !testdir.HasTool(initial.input, "mcp__github__list_pull_requests") || testdir.HasTool(initial.input, "mcp__github__create_pull_request") {
		t.Fatal("expected only reads before access changed")
	}
	initial.reply <- testdir.CallReply("plan", "title", "Prepare a release", "body", "Create the pull request.")
	card := s.chatAskPath("plan")
	writes.Store(true)
	c.call("POST", card, wire{"decision": "approve", "mode": "full"}, 200)
	check("Plan", 3)
	turn := func(word string, n int) { s.sendMessage(s.path, word); check(word, n) }
	writes.Store(false)
	c.mcpTest(entry)
	turn("Read only again", 1)
	writes.Store(true)
	c.mcpTest(entry)
	turn("After reconnect", 3)
	c.call("PUT", "/api/mcp/github", wire{"from": "github", "command": cmd, "tools": tools[:1]}, 200)
	turn("Only selected", 1)
	if row := c.mcpRows()["github"]; row.ReadOnly || row.GitHub != "github.com" || len(row.Available) != 3 || len(row.Offers) != 1 {
		t.Errorf("server and selection: %+v", row)
	}
	c.call("PUT", "/api/mcp/github", wire{"from": "github", "command": cmd, "tools": []string{}}, 200)
	turn("Nothing selected", 0)
	if row := c.mcpRows()["github"]; row.Tools == nil || len(row.Offers) != 0 || len(row.Available) != 3 {
		t.Errorf("empty selection: %+v", row)
	}
}

// Behavior M3: a server added, edited and removed in the MCP settings changes the tools of the next
// conversation; a server whose login refresh was refused leaves only itself out. A conversation that has the
// removed server open cannot call it.
func TestSRTChatMCPSettings(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	calls := make(chan string, 8)
	desk := testdir.Server(t, deskRPC(t, calls))
	repo := projectRepo(t) // removed after the console stops
	offered := func(lookup, reserve bool) testdir.Answer {
		return testdir.Check(testdir.Text("Ready."), func(q codex.Request) {
			if testdir.HasTool(q, "mcp__desk__lookup") != lookup || testdir.HasTool(q, "mcp__desk__reserve") != reserve || testdir.HasTool(q, "mcp__vault__lookup") {
				t.Errorf("tools offered: desk lookup %v reserve %v, want %v %v; vault %v", testdir.HasTool(q, "mcp__desk__lookup"), testdir.HasTool(q, "mcp__desk__reserve"), lookup, reserve, testdir.HasTool(q, "mcp__vault__lookup"))
			}
		})
	}
	lookup, again := testdir.Call("mcp__desk__lookup"), testdir.Call("mcp__desk__lookup")
	c := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Steps(offered(true, false), offered(true, true), offered(false, false),
		testdir.Fixed(testdir.Reply(lookup)), chatToolReply(t, lookup.CallID, testdir.Text("Gone."), "끄거나 지우거나"),
		testdir.Fixed(testdir.Reply(again)), chatToolReply(t, again.CallID, testdir.Text("Back.")), offered(false, false), offered(false, false))))
	c.waitCleanup()
	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	checkGitHubTools(t, repo)
	path := filepath.Join(profile, ".theora", "secrets", "mcp.json")
	vault := newAuthDesk(t)
	c.call("PUT", "/api/mcp/vault", map[string]any{"url": vault.url}, 200)
	c.mcpLogin("vault")
	saveToken(t, filepath.Join(profile, ".theora", "secrets", "mcp-oauth", "vault.json"), func(token map[string]any) {
		token["expiry"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	})
	vault.set(func() { vault.refusal = 400 })
	var open string
	for i, change := range []func(){
		func() {
			c.call("PUT", "/api/mcp/desk", map[string]any{"url": desk, "external": false, "tools": []string{"lookup"}}, 200)
		},
		func() {
			c.call("PUT", "/api/mcp/desk", map[string]any{"from": "desk", "url": desk, "external": false}, 200)
		},
		func() { c.call("PUT", "/api/mcp/desk/on", map[string]bool{"on": false}, 200) },
	} {
		change()
		if servers := readMCPFile(t, path); servers["desk"] == nil || i == 0 && servers["desk"]["tools"] == nil || i == 1 && servers["desk"]["tools"] != nil {
			t.Fatalf("mcp.json after change %d: %v", i, servers)
		}
		question := fmt.Sprintf("Hello %d", i)
		s.path = c.createConversation(repo, question)
		s.chatFinish(question)
		if i == 1 {
			open = s.path
		}
	}
	s.path = open
	s.sendMessage(open, "Look up")
	s.chatFinish("Look up")
	select {
	case name := <-calls:
		t.Fatalf("the server that is off got %s", name)
	default:
	}
	// The conversation that has it open calls it again from the next word on.
	c.call("PUT", "/api/mcp/desk/on", map[string]bool{"on": true}, 200)
	s.sendMessage(open, "Look up again")
	var card string
	waitConsole(t, s.events, "MCP permission", func() bool {
		if p := s.view(open).Pending; p != nil {
			card = p.ID
		}
		return card != ""
	})
	s.call("POST", open+"/asks/"+card, map[string]string{"decision": "allow_once"}, 200)
	s.chatFinish("Look up again")
	select {
	case <-calls:
	default:
		t.Fatal("the server that is on again got no call")
	}
	// A conversation begun without the server never has it, and neither has one that forks off.
	var made struct{ ID string }
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"project": repo, "text": "Without", "model": modelTarget("openai", "chat"), "left_out": []string{"mcp:desk"}}, 200), &made); err != nil {
		t.Fatal(err)
	}
	s.path = "/api/conversations/" + made.ID
	s.chatFinish("Without")
	if err := json.Unmarshal(c.call("POST", s.path+"/fork", map[string]int64{"answer": lines(s.view(s.path), "assistant")[0].ID}, 200), &made); err != nil {
		t.Fatal(err)
	}
	s.path = "/api/conversations/" + made.ID
	s.sendMessage(s.path, "Still without")
	s.chatFinish("Still without")
}
