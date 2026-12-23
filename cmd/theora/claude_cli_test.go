package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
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
	path := c.createWithModel(repo, "first-message review @../private.txt", "full", modelTarget(claudeID, "claude-sonnet-5-5"))
	c.waitReply(events, path, "answer from claude-cli")
	c.call("DELETE", "/api/accounts/"+codexID, nil, 200)
	if data, err := os.ReadFile(filepath.Join(repo, "edition.txt")); err != nil || string(data) != "finished" {
		t.Fatal(string(data), err)
	}
	checkClaudeClean(t, dir)
	checkClaudeUsage(t, c)
	// Refreshing reads Claude Code's /usage report, which also names windows the limit events leave out.
	c.call("POST", "/api/accounts/refresh", nil, 200)
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	for _, word := range []string{`"remaining_percent":75`, `"label":"5시간"`, `"remaining_percent":92`, `"label":"7일"`, `"label":"7일 · Fable"`, `"logged_in":true`, `"multi_account":true,"isolation":"theora-srt","id":"claude-cli"`} {
		if !strings.Contains(rows, word) {
			t.Fatal(rows)
		}
	}
	models := string(c.call("GET", "/api/models/used", nil, 200))
	for _, word := range []string{`"model":"claude-sonnet-5-5"`, `"model":"claude-opus-5-5"`, `"model":"claude-haiku-5-5"`, `"transport":"cli","isolation":"theora-srt"`} {
		if !strings.Contains(models, word) {
			t.Fatal(models)
		}
	}
	c.quit()
	c = claudeConsole(t, home, profile, server)
	events = c.events(t.Context(), "")
	c.sendMessage(path, "next-message")
	c.waitReply(events, path, "resumed")
	c.call("PUT", path+"/model", modelTarget(claudeID, "claude-opus-5-5"), 200)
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
	path := c.createWithModel(repo, "ask-card", "default", modelTarget(claudeID, "claude-sonnet-5-5"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	card := chat.sandboxPending()
	// Words the agent wrote before each tool call keep their place ahead of it, so the card
	// comes after the words that lead to it, and nothing is left waiting for the end of the turn.
	order := c.turnOrder(path)
	if card.Action != "write" || card.Target != "approved.txt" || !slices.Equal(order, []string{"checking", "tools", "asking", "permission"}) || c.streamText(path) != "" {
		t.Fatal(card, order, c.streamText(path))
	}
	if got := c.thoughts(path); !slices.Equal(got, []string{"weighing"}) {
		t.Errorf("thinking before the call: %q", got)
	}
	chat.sandboxChange(card, 0, "+allowed")
	chat.sandboxAnswer(card, "allow_once")
	c.waitReply(events, path, "approved")
	if data, err := os.ReadFile(filepath.Join(repo, "approved.txt")); err != nil || string(data) != "allowed" {
		t.Fatal(string(data), err)
	}
	// A word sent while the CLI works reaches it with the next Theora tool result, not after the turn.
	c.sendMessage(path, "mid-turn")
	waitConsole(t, events, "mid-turn working", func() bool {
		return slices.ContainsFunc(c.view(path).Items, func(i conversation.Item) bool { return i.Kind == "assistant" && i.Text == "waiting" })
	})
	c.sendMessage(path, "extra-word")
	c.waitReply(events, path, "got extra-word")
	items := c.view(path).Items
	word := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == "extra-word" })
	reply := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "assistant" && i.Text == "got extra-word" })
	if word < 0 || reply < word {
		t.Fatal(items)
	}
	c.sendMessage(path, "interrupt-now")
	var endpoints []string
	waitConsole(t, events, "child ready", func() bool {
		endpoints = strings.Fields(c.streamText(path))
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

// A question card asked through Claude Code waits for the person beyond Claude Code's 60-second limit
// on a call whose reply has not begun, and the answer reaches the agent. When the agent stops waiting,
// the card closes as canceled, the transcript says the agent got no result, and the turn goes on.
func TestClaudeCLIQuestionCard(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := claudeConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	repo := projectRepo(t)
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "card-wait", "full", modelTarget(claudeID, "claude-sonnet-5-5"))
	card := func(other string) string {
		var p *conversation.Pending
		waitConsole(t, events, "question card", func() bool {
			p = c.view(path).Pending
			return p != nil && p.Tool == "ask_human" && p.ID != other
		})
		return p.ID
	}
	first := card("")
	// The agent marks that the reply to its call has begun; the card is still waiting.
	waitConsole(t, events, "reply begun", func() bool {
		_, err := os.Stat(filepath.Join(repo, "card-open"))
		return err == nil
	})
	c.call("POST", path+"/asks/"+first, conversation.Answer{Decision: "answer", Answers: map[string][]string{"계속할까요?": {"예"}}}, 200)
	second := card(first)
	if err := os.WriteFile(filepath.Join(repo, "leave-card"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	c.waitReply(events, path, "left")
	v := c.view(path)
	askEvent(t, v, "question", first, "answer")
	askEvent(t, v, "question", second, "canceled")
	calls := toolSteps(v)
	if v.Pending != nil || len(calls) != 2 || calls[0].Status != "stopped" || !strings.Contains(c.toolStep(path, calls[0].ID).Output, "도구 호출을 끊음") {
		t.Fatalf("%+v", v)
	}
}

// Claude Code and Anthropic API key accounts share one order. A model picked from the API list runs on
// whichever of them the order puts first, and moving an account in the settings moves the next conversation.
// A conversation stays on the account that answered it last.
func TestCompanyAccountOrder(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"content_block\":{\"type\":\"text\",\"text\":\"direct reply\"}}\n\nevent: content_block_stop\ndata: {}\n\nevent: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n")
	})
	c := claudeConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", wire{"provider": "anthropic", "key": "direct"}, 200)
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	rows := string(c.call("GET", "/api/accounts", nil, 200))
	key, cli := strings.Index(rows, `"account":"anthropic"`), strings.Index(rows, `"account":"claude-cli"`)
	if key < 0 || cli <= key {
		t.Fatal("a new account goes last in its company", rows)
	}
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "company-order first", "full", modelTarget("anthropic", "chat"))
	c.waitReply(events, path, "direct reply")
	// Claude Code takes any model ID of its company, so the model only the API lists runs on both.
	var used struct {
		Models []struct {
			Provider, Model string
			Via             []string
		}
	}
	if err := json.Unmarshal(c.call("POST", "/api/models/used/refresh", wire{}, 200), &used); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(used.Models, func(m struct {
		Provider, Model string
		Via             []string
	}) bool {
		return m.Provider == "anthropic" && m.Model == "chat"
	}); i < 0 || !slices.Equal(used.Models[i].Via, []string{"cli", "direct"}) {
		t.Fatal(used)
	}
	c.call("PUT", "/api/accounts/order", wire{"group": "anthropic", "accounts": []string{"anthropic"}}, 400)
	c.call("PUT", "/api/accounts/order", wire{"group": "anthropic", "accounts": []string{claudeID, "anthropic"}}, 200)
	c.sendMessage(path, "company-order again")
	c.waitReply(events, path, "direct reply")
	next := c.createListedConversation(projectRepo(t), "company-order second", "full", modelTarget("anthropic", "chat"))
	c.waitReply(events, next, "company claude-cli chat")
	c.call("DELETE", "/api/accounts/"+claudeID, nil, 200)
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
	c.call("PUT", "/api/accounts/order", wire{"group": "anthropic", "accounts": keys}, 200)
	c.call("POST", "/api/accounts", wire{"provider": "anthropic", "key": "direct"}, 200)
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Assistant: []config.Target{modelTarget("anthropic", "chat")}}}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", modelTarget(claudeID, "claude-sonnet-5-5"))
	c.waitReply(events, path, "answer from claude-cli-2")
	c.sendMessage(path, "switch-account")
	c.waitReply(events, path, "recovered")
	c.sendMessage(path, "switch-api")
	c.waitReply(events, path, "direct reply")
	checkClaudeFallback(t, c, keys)
	checkAccountLines(t, c, events, path, keys)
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

// checkAccountLines reads the lines that tell why another account answered, then what the conversation says when
// none can, and goes on with the same words once one can again.
func checkAccountLines(t *testing.T, c *testConsole, events consoleEvents, path string, keys []string) {
	t.Helper()
	var changes []string
	for _, item := range c.view(path).Items {
		if s := item.Switched; s != nil {
			changes = append(changes, s.From.Account+" to "+s.To.Account+" "+s.Kind+s.Window)
		}
	}
	if want := []string{keys[0] + " to " + keys[1] + " quota5시간", keys[1] + " to anthropic auth"}; !slices.Equal(changes, want) {
		t.Fatalf("account lines %q, want %q", changes, want)
	}
	c.call("DELETE", "/api/accounts/anthropic", nil, 200)
	c.sendMessage(path, "nobody can answer")
	var v conversation.View
	waitConsole(t, events, "no account can answer", func() bool {
		c.get(path, &v)
		return v.Status == "error"
	})
	var failure struct {
		Kind     string
		Accounts []struct {
			Provider, Account, Kind string
			OpensAt                 time.Time `json:"opens_at"`
		}
	}
	if err := json.Unmarshal(v.Failure, &failure); err != nil || len(failure.Accounts) != 2 {
		t.Fatalf("%s %v", v.Failure, err)
	}
	first, second := failure.Accounts[0], failure.Accounts[1]
	if first.Account != keys[0] || first.Kind != "quota" || time.Until(first.OpensAt) <= 0 || second.Account != keys[1] || second.Kind != "auth" || !second.OpensAt.IsZero() {
		t.Fatalf("%s", v.Failure)
	}
	answers := func() (n int) {
		c.get(path, &v)
		for _, item := range v.Items {
			if item.Kind == "assistant" && item.Text == "direct reply" {
				n++
			}
		}
		return n
	}
	before := answers()
	c.call("POST", "/api/accounts", wire{"provider": "anthropic", "key": "direct"}, 200)
	c.call("POST", path+"/retry", nil, 200)
	waitConsole(t, events, "answer after retry", func() bool { return answers() > before && v.Status == "idle" })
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
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Reader: []config.Target{modelTarget(claudeID, "claude-sonnet-5-5")}}}, 200)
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
	role := []config.Target{modelTarget(claudeID, "claude-sonnet-5-5")}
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
	path := c.createWithModel(projectRepo(t), "srt-probe", "default", modelTarget(claudeID, "claude-sonnet-5-5"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	chat.sandboxAnswer(chat.sandboxPending(), "allow_once")
	c.waitReply(events, path, "isolated")
}
