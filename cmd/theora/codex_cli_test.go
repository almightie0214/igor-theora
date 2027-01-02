package main_test

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func codexConsole(t *testing.T, home, profile, server string) *testConsole {
	t.Helper()
	return startConsole(t, home, profile, server, "PATH="+agentPath(t), "CODEX_HOME=foreign", "OPENAI_API_KEY=foreign", "CODEX_API_KEY=foreign", "OPENAI_BASE_URL=foreign")
}

func asCodex(model string) config.Target {
	return config.Target{Provider: codexID, Model: model, Effort: "low", ServiceTier: "priority"}
}

func TestCodexCLIAccountsAndFallback(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	server := testdir.ModelServer(t, testdir.Check(testdir.Text("direct reply"), func(q codex.Request) {
		text := fixtureJSON(q.Items)
		for _, word := range []string{"first-message", "answer from codex-cli-2", "from Codex", "switch-account", "before quota", "할 일 목록을 저장함", "recovered", "switch-api", "before API"} {
			if !strings.Contains(text, word) {
				t.Error("missing direct handoff", word)
			}
		}
		if q.ServiceTier != "" {
			t.Error("inherited tier", q.ServiceTier)
		}
	}))
	c := codexConsole(t, home, profile, server)
	keys := addCodexAccounts(t, c, profile)
	path := codexFirstMessage(t, c)
	c.quit()
	c = codexConsole(t, home, profile, server)
	events := c.events(t.Context(), "")
	c.sendMessage(path, "switch-account")
	c.waitReply(events, path, "recovered")
	c.sendMessage(path, "switch-api")
	c.waitReply(events, path, "direct reply")
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	if !strings.Contains(rows, `"remaining_percent":0`) || !strings.Contains(rows, `"rejection"`) || !strings.Contains(rows, `"status":403`) {
		t.Fatal(rows)
	}
	logoutCodexAccounts(t, c, profile, keys)
}

func addCodexAccounts(t *testing.T, c *testConsole, profile string) []string {
	t.Helper()
	keys := []string{codexID + "-2", codexID}
	for range keys {
		c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	}
	for _, key := range keys {
		dir := codexHome(profile, key)
		if info, err := os.Stat(dir); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0700 {
			t.Fatal(info, err)
		}
	}
	// The Codex CLI accounts share one order with the OpenAI API key account the home already has.
	c.call("PUT", "/api/accounts/order", wire{"group": "openai", "accounts": append(slices.Clone(keys), "openai")}, 200)
	c.call("POST", "/api/accounts/refresh", nil, 200)
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	for _, part := range []string{`"multi_account":true,"isolation":"theora-srt","id":"codex-cli"`, `"email":"codex-cli-2@example.org"`, `"remaining_percent":75`, `"label":"5시간"`, `"label":"7일"`} {
		if !strings.Contains(rows, part) {
			t.Fatal(rows)
		}
	}
	if strings.Index(rows, `"account":"codex-cli-2"`) > strings.Index(rows, `"account":"codex-cli"`) || strings.Index(rows, `"account":"codex-cli"`) > strings.Index(rows, `"account":"openai"`) ||
		!strings.Contains(rows, `"group":"openai","group_name":"OpenAI"`) {
		t.Fatal(rows)
	}
	c.listChatModels()
	for _, endpoint := range []string{"/api/models", "/api/models/used"} {
		models := string(c.call("GET", endpoint, nil, 200))
		for _, part := range []string{`"transport":"cli"`, `"isolation":"theora-srt"`, `"model":"astra"`, `"model":"second"`, `"efforts":["low","high"]`, `"service_tiers":["priority"]`} {
			if !strings.Contains(models, part) {
				t.Fatal(models)
			}
		}
	}
	return keys
}

func codexFirstMessage(t *testing.T, c *testConsole) string {
	t.Helper()
	target := asCodex("astra")
	roles := config.Roles{Implementer: []config.Target{target}, Orchestrator: []config.Target{modelTarget("openai", "chat")}}
	c.call("PUT", "/api/settings/roles", wire{"roles": roles}, 200)
	roles.Implementer[0].ServiceTier = "flex"
	c.call("PUT", "/api/settings/roles", wire{"roles": roles}, 400)
	events := c.events(t.Context(), "")
	path := c.createListedConversation(projectRepo(t), "first-message", "full", target)
	c.waitReply(events, path, "answer from codex-cli-2")
	if todos := c.view(path).Todos; len(todos) != 1 || todos[0].Body != "from Codex" {
		t.Fatal(todos)
	}
	var report store.UsageReport
	c.get("/api/usage?by=account", &report)
	if u := report.Total; u.CLI != 1 || u.HostCLI != 1 || u.Unknown != 0 || u.Subscriptions != 1 || u.Input != 92 || u.Output != 7 || u.CachedInput != 30 || u.CacheWrite != 2 {
		t.Fatal(u)
	}
	return path
}

func logoutCodexAccounts(t *testing.T, c *testConsole, profile string, keys []string) {
	t.Helper()
	for _, key := range keys {
		dir := codexHome(profile, key)
		c.call("DELETE", "/api/accounts/"+key, nil, 200)
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal(dir, err)
		}
		if _, err := os.Stat(dir + ".used"); err != nil {
			t.Fatal(err)
		}
	}
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	third := codexID + "-3"
	dir := codexHome(profile, third)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// Holding a file without FILE_SHARE_DELETE forces a real removal error.
		f, err := os.Open(filepath.Join(dir, "fixture-login"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data := c.call("DELETE", "/api/accounts/"+third, nil, 500)
		if !bytes.Contains(data, []byte("fixture-login")) || !bytes.Contains(data, []byte(third)) {
			t.Fatal(string(data))
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	c.call("DELETE", "/api/accounts/"+third, nil, 200)
}

// A server that ignores the tools policy must never receive a turn, even with full permissions.
func TestCodexCLIRequiresToolControl(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := codexConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	dir := codexHome(profile, codexID)
	testdir.Write(t, filepath.Join(dir, "unsupported"), "old server")
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", asCodex("astra"))
	waitConsole(t, events, "unsupported CLI", func() bool {
		var v conversation.View
		c.get(path, &v)
		if v.Status == "idle" && len(v.Sent) == 0 {
			t.Fatal("unrestricted CLI answered")
		}
		if v.Status == "error" && !strings.Contains(v.Error, "Codex CLI를 업데이트") {
			t.Fatal(v.Error)
		}
		return v.Status == "error"
	})
	if _, err := os.Stat(filepath.Join(dir, "unexpected-input")); !os.IsNotExist(err) {
		t.Fatal("turn submitted", err)
	}
}

// Codex as the reader answers of a page and of MCP output. It takes no PDF, so the assistant hears that it was not read, and the
// person reads why.
func TestCodexCLIReader(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	page := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/plan.pdf" {
			w.Write(testPDF("plan.pdf"))
			return
		}
		io.WriteString(w, "Doors open at noon.")
	})
	read := testdir.Call("web_read", "url", page, "question", "Opening time?")
	plan := testdir.Call("web_read", "url", page+"/plan.pdf", "question", "Gates?")
	search := testdir.Call("web_search", "query", "edition", "question", "Edition?")
	server := testdir.ModelServer(t, testdir.Steps(
		testdir.Fixed(testdir.Reply(read)), chatToolReply(t, read.CallID, testdir.Text("At noon."), "Doors open at noon.", page),
		testdir.Fixed(testdir.Reply(search)), chatToolReply(t, search.CallID, testdir.Text("Cannot search."), "웹 검색이 없는 provider: codex-cli"),
		testdir.Fixed(testdir.Reply(plan)), chatToolReply(t, plan.CallID, testdir.Text("The plan is unread."), "Codex reads no PDF")))
	c := codexConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Reader: []config.Target{asCodex("astra")}}}, 200)
	c.call("POST", "/api/permissions", wire{"action": "web", "target": "127.0.0.1", "effect": "allow"}, 200)
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(projectRepo(t), "Opening time? "+page, "full")
	c.waitReply(events, path, "At noon.")
	c.sendMessage(path, "Edition?")
	c.waitReply(events, path, "Cannot search.")
	c.sendMessage(path, "Gates?")
	c.waitReply(events, path, "The plan is unread.")
	if !slices.ContainsFunc(c.view(path).Items, func(i conversation.Item) bool {
		return i.Kind == "notice" && strings.Contains(i.Text, "기록에서 뺌: PDF plan.pdf") && strings.Contains(i.Text, "Codex PDF 입력 미지원")
	}) {
		t.Fatal("no notice of the PDF that Codex does not take")
	}
}

// Codex reserves the mcp__ prefix, but the permission and actual call must still name the original server.
func TestSRTCodexCLIMCP(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	calls := installDeskHTTP(t, home, profile)
	c := codexConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "desk-probe", "default", asCodex("astra"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	card := chat.sandboxPending()
	if card.Target != "desk/reserve" {
		t.Fatal(card)
	}
	chat.sandboxAnswer(card, "allow_once")
	c.waitReply(events, path, "reserved")
	if len(calls) != 1 || <-calls != "reserve" {
		t.Fatal("expected one MCP request")
	}
}

func TestCodexCLIResumeAndStatus(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	cmd := childCLI(t, home, profile, "", "login", codexID)
	cmd.Env = append(cmd.Env, "PATH="+agentPath(t))
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(data), err)
	}
	c := codexConsole(t, home, profile, "")
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", asCodex("astra"))
	c.waitReply(events, path, "answer from codex-cli")
	c.sendMessage(path, "next-message")
	c.waitReply(events, path, "resumed")
	target := asCodex("second")
	target.ServiceTier = "invalid"
	c.call("PUT", path+"/model", target, 400)
	c.call("PUT", path+"/model", asCodex("second"), 200)
	c.sendMessage(path, "change-model")
	c.waitReply(events, path, "changed")
	var report store.UsageReport
	c.get("/api/usage?by=model", &report)
	if u := report.Total; u.CLI != 3 || u.HostCLI != 3 || u.Unknown != 1 || u.Subscriptions != 3 || u.Input != 152 || u.Output != 13 {
		t.Fatal(u)
	}
	c.quit()
	// Reopen pre-upgrade rows that were made with the agent's own tools.
	db := policyDB(t, home)
	if _, err := db.Exec("ALTER TABLE usage DROP COLUMN host_cli"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	c = codexConsole(t, home, profile, "")
	events = c.events(t.Context(), "")
	c.sendMessage(path, "recover-thread")
	c.waitReply(events, path, "restored once")
	c.get("/api/usage?by=model", &report)
	if u := report.Total; u.CLI != 4 || u.HostCLI != 1 {
		t.Fatal("old calls changed execution mode", u)
	}
	c.quit()
	c = codexConsole(t, home, profile, "")
	events = c.events(t.Context(), "")
	c.sendMessage(path, "recover-thread-again")
	c.waitReply(events, path, "restored twice")
	// Codex takes no PDF. The turn goes on without one, and what it did with its tools stays in the record, also after a restart.
	c.call("PUT", path+"/model", asCodex("astra"), 200)
	c.call("POST", path+"/messages", wire{"text": "plan-attached", "files": c.attach(path, codex.File{Name: "plan.pdf", Data: []byte("%PDF-1.4\n%%EOF\n")})}, 200)
	c.waitReply(events, path, "plan missed")
	c.call("PUT", path+"/model", asCodex("second"), 200)
	c.sendMessage(path, "after-plan")
	c.waitReply(events, path, "plan remembered")
	c.quit()
	c = codexConsole(t, home, profile, "")
	events = c.events(t.Context(), "")
	c.sendMessage(path, "after-plan-again")
	c.waitReply(events, path, "plan still missed")
	dir := codexHome(profile, codexID)
	if err := os.Remove(filepath.Join(dir, "fixture-login")); err != nil {
		t.Fatal(err)
	}
	if rows := c.call("GET", "/api/accounts", nil, 200); !bytes.Contains(rows, []byte("codex login status")) || bytes.Contains(rows, []byte(`"logged_in":true`)) {
		t.Fatal(string(rows))
	}
}

func codexProjectConsole(t *testing.T, home, profile, repo string) *testConsole {
	t.Helper()
	pathEnv := agentPath(t)
	if runtime.GOOS == "windows" {
		// Like the npm shim, look up node on PATH. A project-local program
		// must never win that search, including during login and status.
		bin := testdir.New(t)
		for path, body := range map[string]string{
			filepath.Join(bin, "codex.cmd"): "@node %*\r\n",
			filepath.Join(bin, "node.cmd"):  `@"` + binaryPath("codex") + `" %*`,
			filepath.Join(repo, "node.cmd"): "@exit /b 17\r\n",
		} {
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		pathEnv = bin + ";" + pathEnv
	}
	cmd := childCLI(t, home, profile, "", "console", "--port", "0")
	cmd.Dir = repo
	cmd.Env = append(cmd.Env, "PATH="+pathEnv, "TEMP="+profile, "TMP="+profile, "THEORA_EXPECT_PROJECT="+repo)
	return runConsole(t, home, "", cmd, nil)
}

func TestCodexCLIApprovalAndInterrupt(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	c := codexProjectConsole(t, home, profile, repo)
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "ask-card", "default", asCodex("astra"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	card := chat.sandboxPending()
	// Two messages before one tool call stay together, as separate paragraphs, ahead of its card.
	if order := c.turnOrder(path); card.Action != "write" || card.Target != "note.txt" || !slices.Equal(order, []string{"checking\n\nasking", "permission"}) || c.streamText(path) != "" {
		t.Fatal(card, order, c.streamText(path))
	}
	chat.sandboxAnswer(card, "allow_once")
	card = chat.sandboxPending()
	if card.Action != "shell" {
		t.Fatal(card)
	}
	chat.sandboxAnswer(card, "deny")
	c.waitReply(events, path, "approved")
	if _, err := os.Stat(filepath.Join(repo, "blocked.txt")); !os.IsNotExist(err) {
		t.Fatal("denied shell ran", err)
	}
	if data, err := os.ReadFile(filepath.Join(repo, "note.txt")); err != nil || string(data) != "approved" {
		t.Fatal(string(data), err)
	}
	c.sendMessage(path, "interrupt-now")
	var endpoints []string
	waitConsole(t, events, "child ready", func() bool {
		endpoints = strings.Fields(c.streamText(path))
		return len(endpoints) == 1 && strings.HasPrefix(endpoints[0], "127.0.0.1:")
	})
	if data := c.call("DELETE", "/api/accounts/"+codexID, nil, 500); !bytes.Contains(data, []byte("사용 중")) || !bytes.Contains(data, []byte("cli-accounts")) {
		t.Fatal(string(data))
	}
	c.call("POST", path+"/interrupt", nil, 200)
	waitConsole(t, events, "interrupt", func() bool { return c.view(path).Status == "idle" })
	if _, err := os.Stat(filepath.Join(codexHome(profile, codexID), "interrupted")); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range endpoints {
		addr := strings.TrimSuffix(strings.TrimPrefix(endpoint, "http://"), "/mcp")
		if conn, err := net.Dial("tcp", addr); err == nil {
			conn.Close()
			t.Error("listener survived", addr)
		}
	}
}
