package main_test

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func agentPath(t *testing.T) string {
	t.Helper()
	if err := installAgents(); err != nil {
		t.Fatal(err)
	}
	return fixtureDir + string(os.PathListSeparator) + os.Getenv("PATH")
}
func claudeConsole(t *testing.T, home, profile, server string) *testConsole {
	t.Helper()
	return startConsole(t, home, profile, server, "PATH="+agentPath(t), "ANTHROPIC_API_KEY=foreign", "CLAUDE_CODE_OAUTH_TOKEN=foreign", "CLAUDE_CONFIG_DIR=foreign")
}
func checkClaudeClean(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".theora-turn-") {
			t.Fatalf("prompt retained: %s", e.Name())
		}
	}
}
func TestClaudeCLIAssistant(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	server := usageModelServer(t)
	c := claudeConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	dir := claudeHome(profile, claudeID)
	testdir.Write(t, filepath.Join(dir, ".theora-turn-orphan", "mcp-host.json"), "obsolete")
	events := c.events(t.Context(), "")
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "view.png"), string(chatPicture(t).Data))
	testdir.Write(t, filepath.Join(repo, "edition.txt"), "draft")
	testdir.Write(t, filepath.Join(filepath.Dir(repo), "private.txt"), "private marker")
	path := c.createWithModel(repo, "first-message review @../private.txt", "full", modelTarget(claudeID, "sonnet"))
	c.waitReply(events, path, "answer from claude-cli")
	c.call("DELETE", "/api/accounts/"+codexID, nil, 200)
	if data, err := os.ReadFile(filepath.Join(repo, "edition.txt")); err != nil || string(data) != "finished" {
		t.Fatal(string(data), err)
	}
	checkClaudeClean(t, dir)
	checkClaudeUsage(t, c)
	c.call("POST", "/api/accounts/refresh", nil, 200)
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	for _, word := range []string{`"remaining_percent":75`, `"label":"5시간"`, `"logged_in":true`, `"multi_account":true,"isolation":"theora-srt","id":"claude-cli"`} {
		if !strings.Contains(rows, word) {
			t.Fatal(rows)
		}
	}
	models := string(c.call("GET", "/api/models/used", nil, 200))
	for _, word := range []string{`"model":"sonnet"`, `"model":"opus"`, `"model":"haiku"`, `"transport":"cli","isolation":"theora-srt"`} {
		if !strings.Contains(models, word) {
			t.Fatal(models)
		}
	}
	c.quit()
	c = claudeConsole(t, home, profile, server)
	events = c.events(t.Context(), "")
	c.sendMessage(path, "next-message")
	c.waitReply(events, path, "resumed")
	c.call("PUT", path+"/model", modelTarget(claudeID, "opus"), 200)
	c.sendMessage(path, "change-model")
	c.waitReply(events, path, "changed")
	if err := os.Remove(filepath.Join(dir, "fixture-login")); err != nil {
		t.Fatal(err)
	}
	if rows := c.call("GET", "/api/accounts", nil, 200); !bytes.Contains(rows, []byte("로그인 상태 확인 실패")) || bytes.Contains(rows, []byte(`"logged_in":true`)) {
		t.Fatal(string(rows))
	}
}

func checkClaudeUsage(t *testing.T, c *testConsole) {
	t.Helper()
	var usage store.UsageReport
	c.get("/api/usage?by=model", &usage)
	if u := usage.Total; u.CLI != 1 || u.HostCLI != 1 || u.Subscriptions != 1 || u.Input != 92 || u.CachedInput != 30 || u.CacheWrite != 12 || u.Output != 7 || u.Unknown != 0 {
		t.Fatal(u)
	}
}

func TestClaudeCLIApprovalAndInterrupt(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := claudeConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	repo := projectRepo(t)
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "ask-card", "default", modelTarget(claudeID, "sonnet"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	card := chat.sandboxPending()
	if card.Action != "write" || card.Target != "approved.txt" || c.view(path).Stream != "asking " {
		t.Fatal(card, c.view(path).Stream)
	}
	chat.sandboxAnswer(card, "allow_once")
	c.waitReply(events, path, "approved")
	if data, err := os.ReadFile(filepath.Join(repo, "approved.txt")); err != nil || string(data) != "allowed" {
		t.Fatal(string(data), err)
	}
	c.sendMessage(path, "interrupt-now")
	var endpoints []string
	waitConsole(t, events, "child ready", func() bool {
		endpoints = strings.Fields(c.view(path).Stream)
		return len(endpoints) == 2 && strings.HasPrefix(endpoints[0], "127.0.0.1:")
	})
	dir := claudeHome(profile, claudeID)
	if b := c.call("DELETE", "/api/accounts/"+claudeID, nil, 500); !bytes.Contains(b, []byte("사용 중")) || !bytes.Contains(b, []byte("cli-accounts")) {
		t.Fatal(string(b))
	}
	c.call("POST", path+"/interrupt", nil, 200)
	waitConsole(t, events, "interrupted", func() bool { return c.view(path).Status == "idle" })
	checkClaudeClean(t, dir)
	for _, ep := range endpoints {
		addr := strings.TrimSuffix(strings.TrimPrefix(ep, "http://"), "/mcp")
		if conn, err := net.Dial("tcp", addr); err == nil {
			conn.Close()
			t.Fatal("listener survived", addr)
		}
	}
}
func TestClaudeCLIAccountFallback(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
			return
		}
		if r.Host != "api.anthropic.com" || r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "direct" {
			t.Error("wrong direct API", r.Host, r.URL.Path)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		for _, word := range []string{"first-message", "answer from claude-cli-2", "Check the project files", "switch-account", "before quota", "recovered", "switch-api", "before API", "할 일 목록을 저장함"} {
			if !bytes.Contains(data, []byte(word)) {
				t.Error("missing handoff", word)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"content_block\":{\"type\":\"text\",\"text\":\"direct reply\"}}\n\nevent: content_block_stop\ndata: {}\n\nevent: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n")
	})
	c := claudeConsole(t, home, profile, server)
	keys := []string{claudeID + "-2", claudeID}
	for range keys {
		c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	}
	for _, key := range keys {
		dir := claudeHome(profile, key)
		if s, err := os.Stat(dir); err != nil || runtime.GOOS != "windows" && s.Mode().Perm() != 0700 {
			t.Fatal(s, err)
		}
	}
	c.call("PUT", "/api/accounts/order", wire{"provider": claudeID, "accounts": keys}, 200)
	c.call("POST", "/api/accounts", wire{"provider": "anthropic", "key": "direct"}, 200)
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Assistant: []config.Target{modelTarget("anthropic", "chat")}}}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", modelTarget(claudeID, "sonnet"))
	c.waitReply(events, path, "answer from claude-cli-2")
	c.sendMessage(path, "switch-account")
	c.waitReply(events, path, "recovered")
	c.sendMessage(path, "switch-api")
	c.waitReply(events, path, "direct reply")
	checkClaudeFallback(t, c, keys)
	for _, key := range keys {
		dir := claudeHome(profile, key)
		checkClaudeClean(t, dir)
		c.call("DELETE", "/api/accounts/"+key, nil, 200)
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("account retained", key, err)
		}
		if _, err := os.Stat(dir + ".used"); err != nil {
			t.Fatal(err)
		}
	}
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	if _, err := os.Stat(claudeHome(profile, "claude-cli-3")); err != nil {
		t.Fatal(err)
	}
}

func checkClaudeFallback(t *testing.T, c *testConsole, keys []string) {
	t.Helper()
	var rows struct {
		Accounts []struct {
			Account   string
			Rejection *struct{ Status int }
			Windows   []store.AccountWindow
		}
	}
	c.get("/api/accounts", &rows)
	if len(rows.Accounts) < 2 {
		t.Fatal(fixtureJSON(rows))
	}
	limited, rejected := rows.Accounts[0], rows.Accounts[1]
	if limited.Account != keys[0] || limited.Rejection != nil || len(limited.Windows) == 0 ||
		limited.Windows[0].RemainingPercent == nil || *limited.Windows[0].RemainingPercent != 0 ||
		rejected.Account != keys[1] || rejected.Rejection == nil || rejected.Rejection.Status != 401 {
		t.Fatal(fixtureJSON(rows))
	}
}

func TestClaudeCLIReader(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	call := testdir.Call("web_search", "query", "edition", "question", "edition?")
	server := testdir.ModelServer(t, testdir.Steps(testdir.Fixed(testdir.Reply(call)), chatToolReply(t, call.CallID, testdir.Text("lookup complete"), "Claude evidence")))
	c := claudeConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Reader: []config.Target{modelTarget(claudeID, "sonnet")}}}, 200)
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(projectRepo(t), "edition?", "full")
	c.waitReply(events, path, "lookup complete")
}
func TestClaudeCLITask(t *testing.T) {
	t.Setenv("PATH", agentPath(t))
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	cmd := childCLI(t, home, profile, "", "login", claudeID)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("login: %s %v", out, err)
	}
	role := []config.Target{modelTarget(claudeID, "sonnet")}
	writeSettings(t, home, config.Roles{Orchestrator: role, Implementer: role, Reviewer: role})
	id := registerTask(t, home, profile, repo, "write edition.txt", "edition is approved")
	run := taskRunner(t, home, profile, id, testdir.Fixed(testdir.Text("unexpected direct call")))
	if err := run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(repo, "edition.txt")); err != nil || string(b) != "approved" {
		t.Fatal(string(b), err)
	}
	checkClaudeClean(t, claudeHome(profile, claudeID))
}
func TestSRTClaudeCLIShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	c := claudeConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "srt-probe", "default", modelTarget(claudeID, "sonnet"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	chat.sandboxAnswer(chat.sandboxPending(), "allow_once")
	c.waitReply(events, path, "isolated")
}
