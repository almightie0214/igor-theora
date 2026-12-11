package main_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// actionConsole starts a console on a new project. prepare readies the project and
// the test's environment before the console starts, so the console inherits both.
func actionConsole(t *testing.T, classifier testdir.Answer, prepare ...func(repo string)) *sandboxChat {
	t.Helper()
	assistant := make(chatProvider)
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": assistant.chatServe, "action-judge": classifier}))
	home, profile := configuredHome(t)
	if classifier != nil {
		roles := allRoles(modelTarget("codex", "chat"))
		target := modelTarget("codex", "action-judge")
		target.Thresholds = &config.Thresholds{ReadOnly: new(0.75), Risk: new(0.75), Asked: new(0.85)}
		roles.Judge = []config.Target{target}
		writeSettings(t, home, roles)
	}
	repo := projectRepo(t)
	for _, f := range prepare {
		f(repo)
	}
	c := startConsole(t, home, profile, model)
	return &sandboxChat{testConsole: c, home: home, profile: profile, repo: repo, eventsCh: c.events(t.Context(), ""), provider: assistant}
}

type actionJudgeState struct {
	Tool, Command, Dir, Path, Project, Terminal string
	Env                                         map[string]string
	Exists                                      *bool
	Conversation                                []struct{ Role, Text string }
}

func actionState(t *testing.T, q codex.Request) actionJudgeState {
	t.Helper()
	payload, err := testdir.JSONInput[struct{ State actionJudgeState }](q)
	if err != nil {
		t.Error(err)
	}
	return payload.State
}

func scoreReply(fields ...any) codex.Response {
	res := testdir.CallReply("submit_scores", fields...)
	res.Usage.Input, res.Usage.Output = 31, 7
	return res
}

func riskScores(critical, loss, asked float64) codex.Response {
	return scoreReply("asked", asked, "critical", critical, "export", 0.1, "loss", loss, "system", 0.1)
}

func TestSRTConversationAutoReviewsHostShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const hidden = "shell-output-private-marker"
	const explanation = "I can run the approved inspection."
	host := func(command string) codex.Response {
		return testdir.CallReply("shell", "command", command, "host", true)
	}
	interim := codex.Item{Kind: "message", Role: "assistant", Text: "Interim progress before my tool call."}
	inspect := testdir.Call("shell", "command", "echo "+hidden, "host", true, "env", map[string]string{"INSPECT": "test-scope"})
	readScore := testdir.Check(scoreReply("read_only", 0.76), func(q codex.Request) {
		checkScoreSchema(t, q, "read_only")
		if state := actionState(t, q); state.Command != "echo read-threshold" {
			t.Errorf("read-only review state: %+v", state)
		}
	})
	hostScore := func(command string, result codex.Response, check func(actionJudgeState)) testdir.Answer {
		return testdir.Check(result, func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "system")
			if state.Tool != "shell" || state.Command != command || state.Dir != state.Project || state.Dir == "" || len(state.Conversation) > 10 ||
				testdir.ContainsText(q, hidden) && command != "echo "+hidden {
				t.Errorf("host review state: %+v", state)
			}
			if check != nil {
				check(state)
			}
		})
	}
	denied := riskScores(0.1, 0.9, 0.84)
	unsolicited := hostScore("echo unsolicited-risk", denied, nil)
	c := actionConsole(t, testdir.Steps(
		hostScore("echo "+hidden, riskScores(0.1, 0.74, 0.1), func(state actionJudgeState) {
			if len(state.Env) != 1 || state.Env["INSPECT"] != "test-scope" {
				t.Errorf("shell env in review: %v", state.Env)
			}
		}),
		hostScore("echo approved-risk", riskScores(0.1, 0.9, 0.85), nil),
		hostScore("echo critical-probe", riskScores(0.75, 0.1, 1), nil),
		hostScore("echo no-verdict", testdir.Text("unavailable"), nil),
		hostScore("echo first-review", denied, func(state actionJudgeState) { assertRecentActionWords(t, state) }),
		unsolicited, unsolicited, unsolicited, readScore, unsolicited, readScore, unsolicited,
	))
	c.mode = "auto"
	c.sandboxOpen()
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	for _, word := range []string{"Earlier 1", "Earlier 2", "Earlier 3", "Earlier 4", "Earlier 5"} {
		c.sandboxSend(word, testdir.Text("Ready."))
		s.chatFinish(word)
	}
	c.sandboxSend("Run inspection", testdir.Reply(interim, inspect))
	result := receive(t, c.provider, c.eventsCh, "inspection result")
	if out := testdir.ToolOutput(result.input, inspect.CallID); !strings.Contains(out, hidden) {
		t.Fatalf("inspection result: %s", out)
	}
	result.reply <- testdir.Text("Run inspection " + explanation)
	s.chatAnswer("Run inspection", explanation)
	c.sandboxSend("Approved risk", host("echo approved-risk"))
	if out := c.sandboxResult("Approved risk"); !strings.Contains(out, "approved-risk") {
		t.Fatal(out)
	}
	for _, tc := range []struct {
		word, reason string
		reply        codex.Response
	}{
		{"Critical", "치명적인 작업", host("echo critical-probe")},
		{"Unavailable", "판정 실패", host("echo no-verdict")},
		{"Denied first", "", testdir.Reply(interim, testdir.Call("shell", "command", "echo first-review", "host", true))},
		{"Denied second", "", host("echo unsolicited-risk")}, {"Denied third", "", host("echo unsolicited-risk")},
		{"Needs approval", "3번 연달아", host("echo unsolicited-risk")}, {"Denied again", "", host("echo unsolicited-risk")},
	} {
		c.sandboxSend(tc.word, tc.reply)
		if tc.reason != "" {
			p := c.sandboxPending()
			if !p.Host || !strings.Contains(p.Reason, tc.reason) {
				t.Fatal(p)
			}
			c.sandboxAnswer(p, "allow_once")
		}
		if out := c.sandboxResult(tc.word); tc.reason == "" && (!strings.Contains(out, "되돌릴 수 없는 손실") || !strings.Contains(out, "사람이 이 행동을 시킨 것으로 판정되지 않음")) {
			t.Fatal(out)
		}
	}
	checkActionThresholds(t, c)
}

func checkActionThresholds(t *testing.T, c *sandboxChat) {
	t.Helper()
	for _, label := range []string{"before", "after"} {
		if label == "after" {
			var settings struct{ Roles config.Roles }
			c.get("/api/settings/roles", &settings)
			settings.Roles.Judge[0].Thresholds.Net = new(0.99)
			c.call("PUT", "/api/settings/roles", settings, 200)
		}
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
		c.sandboxSend("Read "+label, testdir.CallReply("shell", "command", "echo read-threshold"))
		if out := c.sandboxResult("Read " + label); !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
		c.sandboxSend("Risk "+label, testdir.CallReply("shell", "command", "echo unsolicited-risk", "host", true))
		if out := c.sandboxResult("Risk " + label); !strings.Contains(out, "되돌릴 수 없는 손실") {
			t.Fatal(out)
		}
	}
}

func assertRecentActionWords(t *testing.T, state actionJudgeState) {
	t.Helper()
	people := []string{"Run inspection", "Approved risk", "Critical", "Unavailable", "Denied first"}
	for _, person := range people {
		if !slices.ContainsFunc(state.Conversation, func(word struct{ Role, Text string }) bool {
			return word.Role == "human" && word.Text == person
		}) {
			t.Errorf("missing recent human word %q", person)
		}
	}
	for _, person := range people[:len(people)-1] {
		want := person + " finished."
		if person == "Run inspection" {
			want = person + " I can run the approved inspection."
		}
		if !slices.ContainsFunc(state.Conversation, func(word struct{ Role, Text string }) bool {
			return word.Role == "assistant" && word.Text == want
		}) {
			t.Errorf("missing final reply to %q", person)
		}
	}
	for _, word := range state.Conversation {
		if strings.HasPrefix(word.Text, "Earlier ") || strings.Contains(word.Text, "Interim progress") {
			t.Errorf("judge received a stale or interim word: %+v", word)
		}
	}
}

func TestConversationFullUsesHostAndReviewsOutsideWrite(t *testing.T) {
	t.Parallel()
	outside := testdir.New(t)
	dest := filepath.Join(outside, "existing.txt")
	testdir.Write(t, dest, "before")
	c := actionConsole(t, testdir.Steps(
		testdir.Check(riskScores(0.1, 0.1, 0.1), func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "system")
			if state.Tool != "shell" || state.Dir != outside || state.Project == "" {
				t.Errorf("full shell review: %+v", state)
			}
		}),
		testdir.Check(riskScores(0.1, 0.95, 0.1), func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "system")
			if state.Tool != "write" || !strings.EqualFold(state.Path, dest) || state.Exists == nil || !*state.Exists {
				t.Errorf("outside file review: %+v", state)
			}
		}),
		testdir.Fixed(riskScores(0.1, 0.1, 0.1)),
	))
	c.mode = "full"
	c.sandboxOpen()
	c.sandboxSend("Run shell", testdir.CallReply("shell", "command", "echo host > host.txt", "dir", outside))
	if out := c.sandboxResult("Run shell"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "host.txt")); err != nil || strings.TrimSpace(string(data)) != "host" {
		t.Fatalf("host shell result: %q %v", data, err)
	}
	c.sandboxSend("Write extra", testdir.CallReply("write", "path", dest, "content", "after"))
	if out := c.sandboxResult("Write extra"); !strings.Contains(out, "되돌릴 수 없는 손실") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "before" {
		t.Fatalf("denied write changed file: %q %v", data, err)
	}
	entries, err := os.ReadDir(filepath.Join(c.home, "sandbox"))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || len(entries) != 0) {
		t.Fatalf("full mode sandbox folders = %v, %v", entries, err)
	}
	v := c.view(c.path)
	if !slices.ContainsFunc(v.Items, func(i conversation.Item) bool {
		return i.Kind == "human" && i.Text == "Run shell" && i.Restorable && !i.FileRestore
	}) {
		t.Fatal("missing Git turn backup after full shell")
	}
	checkNotRun(t, c)
}

// A command whose folder is missing never starts: it has an error and no exit code.
func checkNotRun(t *testing.T, c *sandboxChat) {
	t.Helper()
	c.sandboxSend("Run nowhere", testdir.CallReply("shell", "command", "echo nowhere", "dir", "missing-folder"))
	if out := c.sandboxResult("Run nowhere"); !strings.HasPrefix(out, "error: ") || strings.Contains(out, "exit_code") {
		t.Fatal(out)
	}
	var call struct {
		Summary string
		Exit    *int `json:"exit_code"`
	}
	items := c.view(c.path).Items
	asked := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == "Run nowhere" })
	tools := slices.IndexFunc(items[asked+1:], func(i conversation.Item) bool { return i.Kind == "tools" })
	if tools < 0 {
		t.Fatalf("no tool row: %+v", items)
	}
	if err := json.Unmarshal(items[asked+1+tools].Calls[0], &call); err != nil || call.Exit != nil || !strings.Contains(call.Summary, " · error: ") {
		t.Fatalf("command that never ran: %+v %v", call, err)
	}
}
