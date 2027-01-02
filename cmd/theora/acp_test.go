package main_test

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func addAgent(c *testConsole, scenario string) config.Target {
	c.t.Helper()
	entry := agentConfig(c.t, scenario)
	c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{entry}}, 200)
	return modelTarget(entry.ID, "chat")
}
func TestACPAssistant(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	direct := testdir.Check(testdir.Text("direct-reply"), func(q codex.Request) {
		text := fixtureJSON(q.Items)
		for _, word := range []string{"first-message", "agent reply", "resumed", "agent_read", "native evidence", "notes.txt", "-previous line", "+changed line", "할 일 목록을 저장함"} {
			if !strings.Contains(text, word) {
				t.Errorf("missing %s in direct handoff", word)
			}
		}
	})
	server := testdir.ModelServer(t, direct)
	c := startConsole(t, home, profile, server)
	target := addAgent(c, "http")
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", target)
	c.waitReply(events, path, "agent reply")
	if v := c.view(path); len(v.Todos) != 1 || v.Todos[0].Body != "from ACP" {
		t.Fatal(v.Todos)
	}
	var usage store.UsageReport
	c.get("/api/usage?by=model", &usage)
	if u := usage.Total; u.Input != 71 || u.Output != 13 || u.CachedInput != 9 || u.CLI != 1 || u.Unknown != 0 {
		t.Fatalf("agent receipt: %+v", u)
	}
	c.quit()
	c = startConsole(t, home, profile, server)
	events = c.events(t.Context(), "")
	c.sendMessage(path, "next-message")
	c.waitReply(events, path, "resumed")
	c.listChatModels()
	c.call("PUT", path+"/model", modelTarget("openai", "chat"), 200)
	c.sendMessage(path, "continue directly")
	c.waitReply(events, path, "direct-reply")
	c.call("PUT", path+"/model", target, 200)
	c.sendMessage(path, "after-direct")
	c.waitReply(events, path, "handed off")
}

func TestACPBridgeAndSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	c.call("PUT", settingsProviders, wire{"custom_providers": []wire{{"id": "acp:unsafe", "command": "./relative"}}}, 400)
	target := addAgent(c, "bridge")
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Reader: []config.Target{target}}}, 200)
	empty := config.ProviderSettings{Custom: []config.CustomProvider{}}
	c.call("PUT", settingsProviders, empty, 400)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "bridge test", "full", target)
	c.waitReply(events, path, "agent reply")
	var usage store.UsageReport
	c.get("/api/usage?by=model", &usage)
	if u := usage.Total; u.Unknown != 1 || u.CLI != 1 || u.Subscriptions != 0 {
		t.Fatal(u)
	}
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{}}, 200)
	c.call("PUT", settingsProviders, empty, 200)
	if bytes.Contains(c.call("GET", "/api/accounts", nil, 200), []byte(target.Provider)) {
		t.Fatal("ACP still registered")
	}
}

// An agent asks the person before it changes a file, also when they turned to asking while Theora still backed up what it had
// let the agent change.
func TestACPPermissionsAndCancellation(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	repo := projectRepo(t)
	target := addAgent(c, "cards")
	c.call("POST", "/api/permissions", permission.Rule{Project: repo, Action: "write", Target: "blocked.txt", Effect: "deny"}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "test card", "default", target)
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	p := chat.sandboxPending()
	// The words before each tool call and before the card keep their place ahead of them.
	if order := c.turnOrder(path); p.Action != "write" || p.Target != "note.txt" || !slices.Equal(order, []string{"checking", "tools", "permission", "permission"}) || c.streamText(path) != "" {
		t.Fatal(p, order, c.streamText(path))
	}
	chat.sandboxAnswer(p, "deny")
	c.waitReply(events, path, "denied")
	chat.askedMeanwhile(home)
	c.sendMessage(path, "interrupt-now")
	var addr string
	waitConsole(t, events, "descendant ready", func() bool { addr = c.streamText(path); return strings.HasPrefix(addr, "127.0.0.1:") })
	c.call("POST", path+"/interrupt", nil, 200)
	waitConsole(t, events, "agent interrupted", func() bool { return c.view(path).Status == "idle" })
	data, err := os.ReadFile(filepath.Join(home, "data", "cancelled"))
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{addr, strings.TrimSuffix(strings.TrimPrefix(string(data), "http://"), "/mcp")} {
		if conn, err := net.Dial("tcp", endpoint); err == nil {
			conn.Close()
			t.Errorf("listener survived interrupt: %s", endpoint)
		}
	}
}

func TestACPReadPermissions(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	repo := projectRepo(t)
	target := addAgent(c, "cards")
	for name, effect := range map[string]string{"check.txt": "ask", "second.txt": "ask", "private.txt": "deny", "host.txt": "ask"} {
		c.call("POST", "/api/permissions", permission.Rule{Project: repo, Action: "read", Target: name, Effect: effect}, 200)
	}
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "read-batch", "default", target)
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	for _, name := range []string{"check.txt", "second.txt"} {
		p := chat.sandboxPending()
		if p.Action != "read" || filepath.Base(p.Target) != name {
			t.Fatal(p)
		}
		chat.sandboxAnswer(p, "allow_once")
	}
	p := chat.sandboxPending()
	if p.Action != "read" || p.Target != "host.txt" {
		t.Fatal(p)
	}
	c.call("POST", path+"/asks/"+p.ID, wire{"decision": "deny", "reason": "no host access"}, 200)
	waitConsole(t, events, "idle after second silence", func() bool { return c.view(path).Status == "idle" })
	c.checkReadRefusals(path)
}

func (c *testConsole) checkReadRefusals(path string) {
	t := c.t
	v := c.view(path)
	var notices []string
	for _, item := range v.Items {
		if item.Kind == "notice" && strings.Contains(item.Text, "답 없이") {
			notices = append(notices, item.Text)
		}
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "no host access") || !strings.Contains(notices[0], "host.txt") {
		t.Fatal(notices)
	}
	for _, step := range toolSteps(v) {
		if step.Name == "agent_search" && strings.Contains(c.toolStep(path, step.ID).Output, "private.txt") {
			return
		}
	}
	t.Fatal(toolSteps(v))
}

// askedMeanwhile has the person turn to asking while Theora backs up what it let the agent change.
func (c *sandboxChat) askedMeanwhile(home string) {
	c.t.Helper()
	c.call("PUT", c.path+"/mode", wire{"mode": "full"}, 200)
	c.sendMessage(c.path, "change-one")
	// A change of mode is not consent. Without a judge, get explicit permission.
	p := c.sandboxPending()
	if p.Target != "note.txt" || p.Keep != "" {
		c.t.Fatal(p)
	}
	c.sandboxAnswer(p, "allow_once")
	c.waitReply(c.eventsCh, c.path, "allowed")
	dir := oneArchivePath(c.t, home, "projects", "*", "conversations", filepath.Base(c.path))
	release, err := fileio.LockFile(c.t.Context(), filepath.Join(dir, "objects.lock"), true) // The next backup waits for it.
	if err != nil {
		c.t.Fatal(err)
	}
	c.sendMessage(c.path, "again")
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if begun, _ := filepath.Glob(filepath.Join(dir, "turns.git", "refs", "turns", "*")); len(begun) == 2 {
			break
		} else if time.Now().After(deadline) {
			c.t.Fatal("the backup did not begin: ", begun, release())
		}
	}
	c.call("PUT", c.path+"/mode", wire{"mode": "default"}, 200)
	if err := release(); err != nil {
		c.t.Fatal(err)
	}
	p = c.sandboxPending()
	if p.Target != "another.txt" {
		c.t.Fatal(p)
	}
	c.sandboxAnswer(p, "deny")
	c.waitReply(c.eventsCh, c.path, "denied")
}

func officialConsole(t *testing.T, home, profile, server string) *testConsole {
	t.Helper()
	if err := installAgents(); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, home, profile, server, "PATH="+fixtureDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, id := range []string{"agy", "grok-cli"} {
		c.call("POST", "/api/accounts", wire{"provider": id}, 200)
	}
	return c
}

// officialQuotas refreshes the limits of the official CLIs beside an account asked directly, and returns the account list.
func officialQuotas(t *testing.T, home, profile string) (*testConsole, consoleEvents, string) {
	t.Helper()
	started, release := make(chan struct{}, 1), make(chan struct{})
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agy-usage" {
			holdProvider(t, r, started, release)
			return
		}
		io.WriteString(w, `{"balance":19.5}`)
	})
	c := officialConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", wire{"provider": "agy"}, 200)
	c.call("POST", "/api/accounts", wire{"provider": "coral", "key": "fixture"}, 200)
	held := filepath.Join(home, "data", "usage-held")
	testdir.Write(t, held, server+"/agy-usage")
	events := c.events(t.Context(), "")
	// An account asked directly shows its balance while agy has yet to answer.
	c.heldRefresh("/api/accounts/refresh", started, release, func() {
		waitConsole(t, events, "balance before agy answers", func() bool {
			return bytes.Contains(c.call("GET", "/api/accounts", nil, 200), []byte(`"credits":"$19.50"`))
		})
	})
	c.call("DELETE", "/api/accounts/coral", nil, 200)
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	for _, part := range []string{`"isolation":"agent"`, `"email":"agy-user@example.com"`, `"credits":"27"`} {
		if !strings.Contains(rows, part) {
			t.Fatalf("missing %s: %s", part, rows)
		}
	}
	// The shorter window of each model group comes first, though agy lists the weekly one first.
	rest := rows
	for _, part := range []string{
		`"label":"5h · Gemini Models","remaining_percent":78`,
		`"label":"1주 · Gemini Models","remaining_percent":56`,
		`"label":"5h · Claude and GPT models","remaining_percent":100`,
		`"label":"1주 · Claude and GPT models","remaining_percent":100`,
	} {
		var found bool
		if _, rest, found = strings.Cut(rest, part); !found {
			t.Fatalf("missing or misplaced %s: %s", part, rows)
		}
	}
	return c, events, rows
}

func TestACPOfficial(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c, events, rows := officialQuotas(t, home, profile)
	if strings.Count(rows, `"logged_in":true`) != 2 {
		t.Fatal(rows)
	}
	path := c.agyTools(home, events)
	c.listChatModels()
	models := string(c.call("GET", "/api/models", nil, 200))
	for _, part := range []string{`"context_window":123456`, `"transport":"cli"`, `"grok-test"`, `"low"`, `"model":"gemini-4-hydrogen"`, `"efforts":["low","high"]`, `"model":"claude-opus-5-5"`, `"efforts":["medium","high"]`, `"model":"gemini-pro-orchestrator"`} {
		if !strings.Contains(models, part) {
			t.Fatal(models)
		}
	}
	if strings.Contains(models, "gemini-4-hydrogen-low") || strings.Contains(models, "claude-opus-5-5-high") {
		t.Fatalf("effort-combined model leaked into catalog: %s", models)
	}
	c.call("PUT", path+"/model", modelTarget("grok-cli", "grok-test"), 200)
	c.call("POST", path+"/messages", wire{"text": "image?", "files": c.attach(path, codex.File{Name: "picture", Data: chatPicture(t).Data})}, 200)
	c.waitReply(events, path, "image received")
	var usage store.UsageReport
	c.get("/api/usage?by=model", &usage)
	if usage.Total.Subscriptions != 2 || usage.Total.Input != 172 || usage.Total.Output != 32 {
		t.Fatal(usage.Total)
	}
	c.agyRefusal(path, events)
	if err := os.Remove(filepath.Join(home, "data", "signed-in")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(c.call("GET", "/api/accounts", nil, 200), []byte("agy 로그인 상태 확인 실패")) {
		t.Fatal("stale login")
	}
	c.call("POST", "/api/accounts", wire{"provider": "agy"}, 200)
	for _, id := range []string{"agy", "grok-cli"} {
		c.call("DELETE", "/api/accounts/"+id, nil, 200)
	}
	dir := filepath.Join(profile, ".theora", "secrets", "cli-accounts", "grok-cli", "grok-cli")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("grok credentials retained", err)
	}
}

func (c *testConsole) agyTools(home string, events consoleEvents) string {
	t := c.t
	release := make(chan struct{})
	defer close(release)
	url := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	testdir.Write(t, filepath.Join(home, "data", "cli-progress"), url)
	path := c.createWithModel(projectRepo(t), "official CLI", "full", modelTarget("agy", "gemini-4-hydrogen"))
	see := func(what string, check func(conversation.View) bool) {
		waitConsole(t, events, what, func() bool { return check(c.view(path)) })
		select {
		case release <- struct{}{}:
		case <-time.After(10 * time.Second):
			t.Fatal("agent did not pause at " + what)
		}
	}
	see("headingless thought", func(v conversation.View) bool {
		return v.Thinking != nil && v.Thinking.Title == "Checking the workspace."
	})
	reading := func(v conversation.View) bool {
		return v.Activity == "파일 읽는 중 · info.md" && v.Kind == "read" && v.Thinking == nil && len(toolSteps(v)) == 1 && toolSteps(v)[0].Name == "think"
	}
	see("native read after thought", reading)
	see("parallel command", func(v conversation.View) bool {
		return v.Command != nil && v.Command.N == 0 && v.Command.Line == "echo running"
	})
	see("remaining read", readingAfterCommand)
	see("no native activity", func(v conversation.View) bool { return v.Activity == "" && v.Command == nil && v.Kind == "" })
	card := func(v conversation.View) bool {
		return v.Pending != nil && v.Pending.Tool == "shell" && v.Command != nil && v.Command.Line == "echo agy-shell-output"
	}
	see("host command", card)
	see("wait_result during permission", card)
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	p := chat.sandboxPending()
	if strings.Contains(p.Scope, "자체 셸에서 실행") {
		t.Fatal(p)
	}
	chat.sandboxAnswer(p, "allow_once")
	c.waitReply(events, path, "agent reply")
	v := c.view(path)
	seen := map[string]int{}
	for _, step := range toolSteps(v) {
		seen[step.Name]++
		if step.Name == "agent_mcp" {
			seen[step.Target]++
			if step.Target == "theora/todo" && !strings.Contains(c.toolStep(path, step.ID).Output, "invalid arguments before dispatch") {
				t.Fatal(step)
			}
		}
	}
	if seen["todo"] != 1 || seen["shell"] != 1 || seen["agent_execute"] != 1 || seen["agent_mcp"] != 2 || seen["theora/todo"] != 1 || seen["elsewhere/todo"] != 1 {
		t.Fatal(toolSteps(v))
	}
	for _, item := range v.Items {
		if item.Kind == "notice" && strings.Contains(item.Text, "답 없이") {
			t.Fatal(item)
		}
	}
	return path
}

func readingAfterCommand(v conversation.View) bool {
	return v.Activity == "파일 읽는 중 · info.md" && v.Command == nil && len(toolSteps(v)) == 2
}

func (c *testConsole) agyRefusal(path string, events consoleEvents) {
	c.call("PUT", path+"/model", modelTarget("agy", "gemini-4-hydrogen"), 200)
	c.call("PUT", path+"/mode", wire{"mode": "default"}, 200)
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Orchestrator: []config.Target{modelTarget("grok-cli", "grok-test")}}}, 200)
	c.sendMessage(path, "deny-spoof")
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	p := chat.sandboxPending()
	if p.Action != "shell" || p.Target != "echo spoof" {
		c.t.Fatal(p)
	}
	c.call("POST", path+"/asks/"+p.ID, wire{"decision": "deny", "reason": "not this command"}, 200)
	c.waitReply(events, path, "remaining work complete")
	v := c.view(path)
	steps := toolSteps(v)
	last := steps[len(steps)-4:]
	for i, name := range []string{"agent_execute", "agent_execute", "shell", "todo"} {
		if last[i].Name != name || i < 3 && !strings.Contains(c.toolStep(path, last[i].ID).Output, "not this command") {
			c.t.Fatal(last)
		}
	}
	for _, item := range v.Items {
		if item.Kind == "notice" && strings.Contains(item.Text, "답 없이") {
			c.t.Fatal(item)
		}
	}
	var usage store.UsageReport
	c.get("/api/usage?by=model", &usage)
	if usage.Total.Subscriptions != 4 {
		c.t.Fatal(usage.Total)
	}
}

func TestACPMixedReader(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	call := testdir.Call("web_search", "query", "edition", "question", "edition?")
	answer := testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Steps(testdir.Fixed(testdir.Reply(call)), chatToolReply(t, call.CallID, testdir.Text("fallback complete"), "direct evidence"), testdir.Fixed(testdir.Reply(call)), chatToolReply(t, call.CallID, testdir.Text("ACP complete"), "reader evidence")),
		"reader": testdir.Check(testdir.CallReply("result", "found", true, "title", "direct evidence"), func(q codex.Request) {
			if text := fixtureJSON(q.Items); !strings.Contains(text, "before quota") || !strings.Contains(text, "edition?") {
				t.Errorf("missing reader handoff: %s", text)
			}
		}),
	})
	c := officialConsole(t, home, profile, testdir.ModelServer(t, answer))
	target := addAgent(c, "reader")
	set := func(targets ...config.Target) {
		c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Reader: targets}}, 200)
	}
	set(modelTarget("agy", "gemini-4-hydrogen"), modelTarget("grok-cli", "grok-test"), modelTarget("openai", "reader"))
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(projectRepo(t), "look up edition", "full")
	c.waitReply(events, path, "fallback complete")
	state := string(c.call("GET", "/api/accounts", nil, 200))
	if !strings.Contains(state, `"remaining_percent":0`) || !strings.Contains(state, `"rejection"`) {
		t.Fatal(state)
	}
	target.Model = "reader"
	set(target)
	c.sendMessage(path, "again")
	c.waitReply(events, path, "ACP complete")
}

func TestACPActionJudge(t *testing.T) {
	t.Parallel()
	var judged atomic.Bool
	read := testdir.Check(scoreReply("read_only", 0.9), func(q codex.Request) {
		judged.Store(true)
		if state := actionState(t, q); state.Command != "pwd" {
			t.Error(state.Command)
		}
	})
	c := actionConsole(t, testdir.Steps(read, read, testdir.Fixed(riskScores(0.1, 0.95, 0.1)), testdir.Check(riskScores(0.1, 0.95, 0.99), func(q codex.Request) {
		if !testdir.ContainsText(q, "run the echo check") || !testdir.ContainsText(q, "blocked") {
			t.Error("missing new evidence or earlier automatic refusal")
		}
	})))
	target := addAgent(c.testConsole, "judge")
	path := c.createWithModel(c.repo, "judge this", "default", target)
	c.waitReply(c.eventsCh, path, "judged")
	if !judged.Load() {
		t.Fatal("judge was bypassed")
	}
	c.path = path
	c.call("PUT", path+"/mode", wire{"mode": "full"}, 200)
	c.sendMessage(path, "check after clarification")
	p := c.sandboxPending()
	if p.Tool != "ask_human" {
		t.Fatal(p)
	}
	c.call("POST", path+"/asks/"+p.ID, conversation.Answer{Decision: "answer", Answers: map[string][]string{"Which check?": {"run the echo check"}}}, 200)
	c.waitReply(c.eventsCh, path, "clarified")
}

func TestACPAssistantFallback(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	var calls atomic.Int32
	server := testdir.ModelServer(t, func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if calls.Add(1) == 1 {
			return codex.Response{}, &testdir.HTTPError{Status: 429, Body: `{"error":{"code":"insufficient_quota"}}`, Header: http.Header{"Retry-After": {"0"}}}
		}
		if text := fixtureJSON(q.Items); !strings.Contains(text, "native evidence") || !strings.Contains(text, "agent reply") {
			t.Error("missing ACP history on switch back")
		}
		return testdir.Text("direct after fallback"), nil
	})
	c := startConsole(t, home, profile, server)
	backup := addAgent(c, "http")
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Orchestrator: []config.Target{backup}}}, 200)
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(projectRepo(t), "fallback request", "full")
	c.waitReply(events, path, "agent reply")
	c.sendMessage(path, "retry direct")
	c.waitReply(events, path, "direct after fallback")
}

func TestACPTask(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"apply", "tamper"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			home, profile := testdir.Home(t)
			repo := projectRepo(t)
			entry := agentConfig(t, scenario)
			roles := allRoles(modelTarget(entry.ID, "chat"))
			testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), wire{"roles": roles, "custom_providers": []config.CustomProvider{entry}})
			id := registerTask(t, home, profile, repo, "write edition.txt", "edition is approved")
			run := taskRunner(t, home, profile, id, testdir.Fixed(testdir.Text("unexpected direct call")))
			err := run(t.Context())
			b, readErr := os.ReadFile(filepath.Join(repo, "edition.txt"))
			if scenario == "tamper" {
				if err == nil || !strings.Contains(err.Error(), "후보 사본을 변경") || !os.IsNotExist(readErr) {
					t.Fatalf("tamper: %v, %s", err, b)
				}
				return
			}
			if err != nil || string(b) != "approved" {
				t.Fatalf("applying changes: %v, %s (%v)", err, b, readErr)
			}
		})
	}
}
