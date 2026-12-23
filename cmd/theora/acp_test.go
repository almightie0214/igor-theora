package main_test

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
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
	c.listChatModels("openai")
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
	if got := c.thoughts(path); !slices.Equal(got, []string{"weighing"}) {
		t.Errorf("thinking before the call: %q", got)
	}
	chat.sandboxChange(p, 1, "-old\n+new")
	chat.sandboxAnswer(p, "deny")
	c.waitReply(events, path, "denied")
	c.sendMessage(path, "interrupt-now")
	var addr string
	waitConsole(t, events, "descendant ready", func() bool { addr = c.streamText(path); return strings.HasPrefix(addr, "127.0.0.1:") })
	c.call("POST", path+"/interrupt", nil, 200)
	waitConsole(t, events, "agent interrupted", func() bool { return c.view(path).Status == "idle" })
	data, err := os.ReadFile(filepath.Join(home, "cancelled"))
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

func TestACPOfficial(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := officialConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": "agy"}, 200)
	c.call("POST", "/api/accounts/refresh", nil, 200)
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	for _, part := range []string{
		`"isolation":"agent"`, `"email":"agy-user@example.com"`, `"credits":"27"`,
		`"label":"5h · Gemini Models","remaining_percent":78`,
		`"label":"1주 · Gemini Models","remaining_percent":56`,
		`"label":"5h · Claude and GPT models","remaining_percent":100`,
		`"label":"1주 · Claude and GPT models","remaining_percent":100`,
	} {
		if !strings.Contains(rows, part) {
			t.Fatalf("missing %s: %s", part, rows)
		}
	}
	if strings.Count(rows, `"logged_in":true`) != 2 {
		t.Fatal(rows)
	}
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "official CLI", "full", modelTarget("agy", "gemini-4-hydrogen"))
	c.waitReply(events, path, "agent reply")
	c.listChatModels("agy")
	c.listChatModels("grok-cli")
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
	if err := os.Remove(filepath.Join(home, "signed-in")); err != nil {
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
	c := actionConsole(t, testdir.Check(scoreReply("read_only", 0.9), func(q codex.Request) {
		judged.Store(true)
		if state := actionState(t, q); state.Command != "pwd" {
			t.Error(state.Command)
		}
	}))
	target := addAgent(c.testConsole, "judge")
	path := c.createWithModel(c.repo, "judge this", "default", target)
	c.waitReply(c.eventsCh, path, "judged")
	if !judged.Load() {
		t.Fatal("judge was bypassed")
	}
}

// A command an agent runs in its own shell stays the one that was judged: the person reads all of it in the blocked line
// and in the list of what was allowed, and it passes once.
func TestACPBlockedCallAllowed(t *testing.T) {
	t.Parallel()
	scripts := []string{"console.log(101)", "console.log(202)", "console.log(303)"}
	var judged atomic.Int32
	c := actionConsole(t, testdir.Check(riskScores(0.1, 0.9, 0.1), func(q codex.Request) {
		if state := actionState(t, q); state.Command != "node -" || state.Stdin != scripts[judged.Add(1)-1] {
			t.Errorf("review %d: %+v", judged.Load(), state)
		}
	}))
	c.path = c.createWithModel(c.repo, "run it", "full", addAgent(c.testConsole, "blocked"))
	c.waitReply(c.eventsCh, c.path, "all blocked")
	steps := toolSteps(c.view(c.path))
	if len(steps) != len(scripts) {
		t.Fatalf("lines: %+v", steps)
	}
	for i, script := range scripts {
		if d := c.toolStep(c.path, steps[i].ID); steps[i].Status != "blocked" || !strings.Contains(string(d.Input), script) {
			t.Errorf("blocked line %d: %+v %s", i, steps[i], d.Input)
		}
	}
	c.call("POST", fmt.Sprintf("%s/steps/%d/allow", c.path, steps[0].ID), nil, 200)
	c.waitReply(c.eventsCh, c.path, "ran it")
	ran := toolSteps(c.view(c.path))[len(steps)]
	if d := c.toolStep(c.path, ran.ID); ran.Kind != "shell" || ran.Status != "" || !strings.Contains(string(d.Input), scripts[0]) {
		t.Errorf("line of the call that ran: %+v %s", ran, d.Input)
	}
	var list []conversation.Allowed
	c.get(c.path+"/allowed", &list)
	if len(list) != 1 || list[0].Target != "node -" || list[0].Stdin != scripts[0] || int(judged.Load()) != len(scripts) {
		t.Errorf("allowed: %+v, judged %d times", list, judged.Load())
	}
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
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Assistant: []config.Target{backup}}}, 200)
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(projectRepo(t), "fallback request", "full")
	c.waitReply(events, path, "agent reply")
	c.sendMessage(path, "retry direct")
	c.waitReply(events, path, "direct after fallback")
}

func TestACPTask(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"land", "tamper"} {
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
				t.Fatalf("landing: %v, %s (%v)", err, b, readErr)
			}
		})
	}
}
