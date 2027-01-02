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

	"github.com/almightie0214/igor-theora/core/codex"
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
	for _, word := range []string{`"model":"claude-sonnet-5-5"`, `"model":"claude-opus-5-5"`, `"model":"claude-haiku-5-5"`, `"transport":"cli","subscription":true,"isolation":"theora-srt"`} {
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

// Claude Code shows its model a PDF only in the input of a turn. So the turn begins again with one that the model read or that
// the person sent while it worked. One that the API would not take, or that is too long for the model, leaves the record alone:
// the turn goes on without it, those before it stay, and the person reads why.
func TestClaudeCLIReadPDF(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := claudeConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	repo := projectRepo(t)
	for _, name := range []string{"plan.pdf", "long.pdf"} {
		testdir.Write(t, filepath.Join(repo, name), string(testPDF(name)))
	}
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "read-plan", "full", modelTarget(claudeID, "claude-sonnet-5-5"))
	c.waitReply(events, path, "plan read")
	send := func(text, name string) {
		t.Helper()
		c.call("POST", path+"/messages", wire{"text": text, "files": c.attach(path, codex.File{Name: name, Data: testPDF(name)})}, 200)
	}
	c.sendMessage(path, "ask-first")
	waitConsole(t, events, "question card", func() bool { return c.view(path).Pending != nil })
	send("sent-meanwhile", "sent.pdf")
	c.waitReply(events, path, "sent plan read")
	send("odd-attached", "odd.pdf")
	c.waitReply(events, path, "odd plan missed")
	c.sendMessage(path, "read-long")
	c.waitReply(events, path, "long plan missed")
	for name, why := range map[string]string{"odd.pdf": "could not be processed", "long.pdf": "Prompt is too long"} {
		if !slices.ContainsFunc(c.view(path).Items, func(i conversation.Item) bool {
			return i.Kind == "notice" && strings.Contains(i.Text, "기록에서 뺌: PDF "+name+" ·") && strings.Contains(i.Text, why)
		}) {
			t.Errorf("no notice of %s", name)
		}
	}
	checkClaudeClean(t, claudeHome(profile, claudeID))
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
	// The lists tell what answers while the first turn still goes on.
	if got := c.answeredBy(path); !slices.Equal(got, []string{claudeID}) {
		t.Fatal("what answers in the first turn: ", got)
	}
	chat.sandboxAnswer(card, "allow_once")
	c.waitReply(events, path, "approved")
	if data, err := os.ReadFile(filepath.Join(repo, "approved.txt")); err != nil || string(data) != "allowed" {
		t.Fatal(string(data), err)
	}
	// A word sent while the CLI works reaches it at once, with the result of a Theora tool that runs or without one.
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
	c.sendMessage(path, "mid-answer")
	waitConsole(t, events, "answer begun", func() bool { return c.streamText(path) == "thinking aloud" })
	c.sendMessage(path, "answer-now")
	c.waitReply(events, path, "got answer-now")
	if got := said(c.view(path)); !slices.Equal(got[len(got)-4:], []string{"mid-answer", "thinking aloud", "answer-now", "got answer-now"}) {
		t.Fatalf("after a word during the answer: %q", got)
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
	type reached struct {
		Transport    string
		Subscription bool
	}
	var used struct {
		Models []struct {
			Provider, Model string
			Via             []reached
		}
	}
	if err := json.Unmarshal(c.call("POST", "/api/models/used/refresh", wire{}, 200), &used); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(used.Models, func(m struct {
		Provider, Model string
		Via             []reached
	}) bool {
		return m.Provider == "anthropic" && m.Model == "chat"
	}); i < 0 || !slices.Equal(used.Models[i].Via, []reached{{"cli", true}, {"direct", false}}) {
		t.Fatal(used)
	}
	var known struct {
		Providers []struct {
			ID string
			reached
		}
	}
	if err := json.Unmarshal([]byte(rows), &known); err != nil {
		t.Fatal(err)
	}
	ways := map[string]reached{}
	for _, p := range known.Providers {
		ways[p.ID] = p.reached
	}
	if ways[claudeID] != (reached{"cli", true}) || ways["claude"] != (reached{"direct", true}) || ways["anthropic"] != (reached{"direct", false}) {
		t.Fatal("how each provider is reached: ", ways)
	}
	c.call("PUT", "/api/accounts/order", wire{"group": "anthropic", "accounts": []string{"anthropic"}}, 400)
	c.call("PUT", "/api/accounts/order", wire{"group": "anthropic", "accounts": []string{claudeID, "anthropic"}}, 200)
	c.sendMessage(path, "company-order again")
	c.waitReply(events, path, "direct reply")
	next := c.createListedConversation(projectRepo(t), "company-order second", "full", modelTarget("anthropic", "chat"))
	c.waitReply(events, next, "company claude-cli chat")
	// Both have the model of the API list, and the lists tell what answered each of them.
	for path, provider := range map[string]string{path: "anthropic", next: claudeID} {
		if got := c.answeredBy(path); !slices.Equal(got, []string{provider}) {
			t.Errorf("%s was answered by %v, want %s", path, got, provider)
		}
	}
	c.call("DELETE", "/api/accounts/"+claudeID, nil, 200)
}

// answeredBy are the providers that the list of conversations says answered one of them.
func (c *testConsole) answeredBy(path string) (providers []string) {
	c.t.Helper()
	var rows []conversation.ListEntry
	c.get("/api/conversations", &rows)
	for _, row := range rows {
		if !strings.HasSuffix(path, "/"+row.ID) {
			continue
		}
		for _, t := range row.Answered {
			providers = append(providers, t.Provider)
		}
	}
	return providers
}

func TestClaudeCLIAccountFallback(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	server := testdir.ProviderServer(t, func(w http.ResponseWriter, r *http.Request) {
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
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Orchestrator: []config.Target{modelTarget("anthropic", "chat")}}}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "first-message", "full", modelTarget(claudeID, "claude-sonnet-5-5"))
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
	page := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "edition") })
	call := testdir.Call("web_read", "url", page, "question", "edition?")
	server := testdir.ModelServer(t, testdir.Steps(testdir.Fixed(testdir.Reply(call)), chatToolReply(t, call.CallID, testdir.Text("lookup complete"), "Claude evidence")))
	c := claudeConsole(t, home, profile, server)
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	c.call("PUT", "/api/settings/roles", wire{"roles": config.Roles{Reader: []config.Target{modelTarget(claudeID, "claude-sonnet-5-5")}}}, 200)
	events := c.events(t.Context(), "")
	c.call("POST", "/api/permissions", wire{"action": "web", "target": "127.0.0.1", "effect": "allow"}, 200)
	path := c.createConversationWithMode(projectRepo(t), "edition? "+page, "full")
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
	// Nobody chose a model, and no console was open to read the lists.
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
	repo := projectRepo(t)
	path := c.createWithModel(repo, "srt-probe", "default", modelTarget(claudeID, "claude-sonnet-5-5"))
	chat := sandboxChat{testConsole: c, path: path, eventsCh: events}
	// No model can judge here, and still only the command that has to write is asked about.
	card := chat.sandboxPending()
	if card.Target != "echo allowed> allowed.txt" {
		t.Fatalf("card: %+v", card)
	}
	chat.sandboxAnswer(card, "allow_once")
	c.waitReply(events, path, "isolated")
	if _, err := os.Stat(filepath.Join(repo, "allowed.txt")); err != nil {
		t.Fatal(err)
	}
}
