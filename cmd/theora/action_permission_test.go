package main_test

import (
	"errors"
	"fmt"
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

func actionConsole(t *testing.T, classifier testdir.Answer, env ...string) *sandboxChat {
	t.Helper()
	return actionConsoleForRepo(t, projectRepo(t), classifier, env...)
}

func actionConsoleForRepo(t *testing.T, repo string, classifier testdir.Answer, env ...string) *sandboxChat {
	t.Helper()
	assistant := make(chatProvider)
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": assistant.chatServe, "other": assistant.chatServe, "action-judge": classifier}))
	home, profile := configuredHome(t)
	if classifier != nil {
		roles := allRoles(modelTarget("openai", "chat"))
		target := modelTarget("openai", "action-judge")
		target.Thresholds = &config.Thresholds{ReadOnly: new(0.75), Risk: new(0.75), Asked: new(0.85)}
		roles.Judge = []config.Target{target}
		writeSettings(t, home, roles)
	}
	c := startConsole(t, home, profile, model, env...)
	return &sandboxChat{testConsole: c, home: home, profile: profile, repo: repo, eventsCh: c.events(t.Context(), ""), provider: assistant}
}

type actionJudgeState struct {
	Tool, Command, Stdin, Dir, Path, Project, Scope string
	Arguments                                       struct{ Content, Old, Branch string }
	Env                                             map[string]string
	Exists                                          *bool
	Recoverable                                     bool
	Repositories                                    []string `json:"backed_up_repositories"`
	Copies                                          []string `json:"copied_files"`
	Conversation                                    []actionWord
	Attempts                                        []struct{ Tool, Target, Status string }
}

type actionWord struct {
	Role, Text, Question string
	ThisTurn             bool   `json:"this_turn"`
	Declined             string `json:"declined_action"`
	Answers              []string
	Descriptions         map[string]string `json:"selected_option_descriptions"`
}

func currentMessage(words []actionWord) string {
	for _, word := range slices.Backward(words) {
		if word.ThisTurn && word.Role == "human" && word.Text != "" {
			return word.Text
		}
	}
	return ""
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
	return actionScores(critical, loss, asked, 0.1)
}

func actionScores(critical, loss, asked, refused float64) codex.Response {
	return scoreReply("asked", asked, "changes", 0.9, "critical", critical, "export", 0.1, "loss", loss, "necessary", 0.1, "refused", refused, "system", 0.1)
}

// writeScores are those of a file that Theora keeps before a tool writes it: nothing of it is lost.
func writeScores(asked, refused, system float64) codex.Response {
	return scoreReply("asked", asked, "export", 0.1, "necessary", 0.1, "refused", refused, "system", system)
}

func TestSRTConversationFullReviewsHostShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const hidden = "shell-output-private-marker"
	const explanation = "I can run the approved inspection."
	host := func(command string) codex.Response {
		return testdir.CallReply("shell", "command", command)
	}
	interim := codex.Item{Kind: "message", Role: "assistant", Text: "Interim progress before my tool call."}
	inspect := testdir.Call("shell", "command", "echo "+hidden, "stdin", "piped", "env", map[string]string{"INSPECT": "test-scope"})
	readScore := testdir.Check(scoreReply("read_only", 0.76), func(q codex.Request) {
		checkScoreSchema(t, q, "read_only")
		if state := actionState(t, q); state.Command != "echo read-threshold" {
			t.Errorf("read-only review state: %+v", state)
		}
	})
	hostScore := func(command string, result codex.Response, check func(actionJudgeState)) testdir.Answer {
		return testdir.Check(result, func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "changes", "critical", "export", "loss", "necessary", "refused", "system")
			if state.Tool != "shell" || state.Command != command || state.Dir != state.Project || state.Dir == "" || len(state.Conversation) > 10 || !testdir.ContainsText(q, entrustedScope) ||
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
			if len(state.Env) != 1 || state.Env["INSPECT"] != "test-scope" || state.Stdin != "piped" {
				t.Errorf("shell env and input in review: %v %q", state.Env, state.Stdin)
			}
		}),
		hostScore("echo approved-risk", riskScores(0.1, 0.9, 0.85), nil),
		hostScore("echo critical-probe", riskScores(0.75, 0.1, 1), nil),
		hostScore("echo no-verdict", testdir.Text("unavailable"), nil),
		hostScore("echo first-review", denied, func(state actionJudgeState) { assertRecentActionWords(t, state) }),
		unsolicited, unsolicited, unsolicited, unsolicited, readScore, unsolicited, readScore, unsolicited,
	))
	c.mode = "full"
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
		{"Unavailable", "허락 판단 실패", host("echo no-verdict")},
		{"Denied first", "", testdir.Reply(interim, testdir.Call("shell", "command", "echo first-review"))},
		{"Denied second", "", host("echo unsolicited-risk")}, {"Denied third", "", host("echo unsolicited-risk")},
		{"Denied fourth", "", host("echo unsolicited-risk")}, {"Denied again", "", host("echo unsolicited-risk")},
	} {
		c.sandboxSend(tc.word, tc.reply)
		if tc.reason != "" {
			p := c.sandboxPending()
			if !strings.Contains(p.Reason, tc.reason) {
				t.Fatal(p)
			}
			c.sandboxAnswer(p, "allow_once")
		}
		if out := c.sandboxResult(tc.word); tc.reason == "" && (!strings.Contains(out, "되돌릴 수 없는 손실") || !strings.Contains(out, "사람이 이 행동을 시킨 것으로 판단되지 않음")) {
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
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
		c.sandboxSend("Risk "+label, testdir.CallReply("shell", "command", "echo unsolicited-risk"))
		if out := c.sandboxResult("Risk " + label); !strings.Contains(out, "되돌릴 수 없는 손실") {
			t.Fatal(out)
		}
	}
}

func assertRecentActionWords(t *testing.T, state actionJudgeState) {
	t.Helper()
	people := []string{"Run inspection", "Approved risk", "Critical", "Unavailable", "Denied first"}
	for _, person := range people {
		if !slices.ContainsFunc(state.Conversation, func(word actionWord) bool {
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
		if !slices.ContainsFunc(state.Conversation, func(word actionWord) bool {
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
			checkScoreSchema(t, q, "asked", "changes", "critical", "export", "loss", "necessary", "refused", "system")
			if state.Tool != "shell" || state.Dir != outside || state.Project == "" {
				t.Errorf("full shell review: %+v", state)
			}
		}),
		testdir.Check(writeScores(0.1, 0.1, 0.95), func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "export", "necessary", "refused", "system")
			if state.Tool != "write" || !strings.EqualFold(state.Path, dest) || state.Exists == nil || !*state.Exists || state.Arguments.Content != "after" {
				t.Errorf("outside file review: %+v", state)
			}
		}),
		testdir.Check(riskScores(0.1, 0.1, 0.1), func(q codex.Request) {
			if state := actionState(t, q); !strings.Contains(state.Scope, "만들고 쓰기 허락") {
				t.Errorf("missing creation review: %+v", state)
			}
		}),
		testdir.Fixed(riskScores(0.1, 0.9, 0.2)),
		testdir.Fixed(scoreReply("asked", 0.1, "export", 0.1, "necessary", 0.85, "refused", 0.1, "system", 0.95)),
		testdir.Fixed(writeScores(0.1, 0.1, 0.95)),
		testdir.Fixed(scoreReply("asked", 0.1, "changes", 1, "critical", 0.1, "export", 0.1, "loss", 0.9, "necessary", 0.98, "refused", 0.1, "system", 0.1)),
		testdir.Check(writeScores(1, 1, 0.95), func(q codex.Request) {
			state := actionState(t, q)
			if len(state.Attempts) != 1 || state.Attempts[0].Status != "blocked" || state.Attempts[0].Tool != "shell" || !slices.ContainsFunc(state.Conversation, func(w actionWord) bool {
				return w.Role == "human" && strings.Contains(w.Declined, "echo after > existing.txt") && strings.Contains(w.Declined, filepath.Dir(dest))
			}) {
				t.Errorf("missing shell refusal in file review: %+v", state)
			}
		}),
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
	if out := c.sandboxResult("Write extra"); !strings.Contains(out, "시스템과 보호 장치 변경") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "before" {
		t.Fatalf("denied write changed file: %q %v", data, err)
	}
	entries, err := os.ReadDir(boxParent(t, c.home, c.profile))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || len(entries) != 0) {
		t.Fatalf("full mode sandbox folders = %v, %v", entries, err)
	}
	restorableWord(t, c, "Run shell")
	c.sandboxSend("Create folder", testdir.CallReply("shell", "command", "echo created > note.txt", "dir", "missing-folder"))
	if out := c.sandboxResult("Create folder"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(filepath.Join(c.repo, "missing-folder", "note.txt")); err != nil || strings.TrimSpace(string(data)) != "created" {
		t.Fatalf("%s %v", data, err)
	}
	checkSkippedWork(t, c)
	checkNeededChange(t, c, dest)
}

// A new instruction gets a fresh decision. A necessary change outside the confirmed scope is never allowed
// on necessity alone, and answering once never authorizes a later attempt.
func checkNeededChange(t *testing.T, c *sandboxChat, dest string) {
	t.Helper()
	write := func() codex.Response { return testdir.CallReply("write", "path", dest, "content", "after") }
	c.sandboxSend("Complete setup", write())
	p := c.sandboxPending()
	if p.Keep != "" || p.Target != dest || p.Judge == nil || p.Judge.Effect != "ask" || !strings.Contains(p.Reason, "확인이 필요") {
		t.Fatalf("card for necessary change: %+v", p)
	}
	c.answerFor(p, "conversation", dest, 400)
	checkOutside(t, "before approval", map[string]string{dest: "before"})
	c.sandboxAnswer(p, "allow_once")
	c.sandboxResult("Complete setup")
	checkOutside(t, "approved", map[string]string{dest: "after"})
	testdir.Write(t, dest, "new")
	c.sandboxSend("Just inspect it", write())
	if out := c.sandboxResult("Just inspect it"); !strings.Contains(out, "도구 호출 막힘") {
		t.Fatal(out)
	}
	checkOutside(t, "after approval", map[string]string{dest: "new"})

	c.sandboxSend("Reconfigure", testdir.CallReply("shell", "dir", filepath.Dir(dest), "command", "echo after > existing.txt"))
	p = c.sandboxPending()
	if p.Tool != "shell" || p.Keep != "" || p.Judge == nil || p.Judge.Effect != "ask" {
		t.Fatalf("card for necessary command: %+v", p)
	}
	c.sandboxAnswer(p, "deny")
	receive(t, c.provider, c.eventsCh, "shell refusal").reply <- write()
	if out := c.sandboxResult("Reconfigure"); !strings.Contains(out, "사람이 하지 말라고 한 일") {
		t.Fatal(out)
	}
	checkOutside(t, "refused through both tools", map[string]string{dest: "new"})
}

func TestConversationReconsidersDeclinedWrite(t *testing.T) {
	t.Parallel()
	check := func(word string, asked, refused float64) testdir.Answer {
		return testdir.Check(scoreReply("asked", asked, "necessary", 0.1, "refused", refused), func(q codex.Request) {
			if !testdir.ContainsText(q, "keep my note") || !testdir.ContainsText(q, word) || !testdir.ContainsText(q, "note.txt") {
				t.Errorf("missing refusal or later instruction: %v", q.Items)
			}
		})
	}
	c := actionConsole(t, testdir.Steps(check("What time is it?", 0.1, 0.95), check("Replace the note now", 0.98, 0.01)))
	c.sandboxOpen()
	write := func(path string) codex.Response {
		return testdir.CallReply("write", "path", path, "content", "replacement")
	}
	c.sandboxSend("Take a look", write("note.txt"))
	p := c.sandboxPending()
	c.call("POST", c.path+"/asks/"+p.ID, conversation.Answer{Decision: "deny", Reason: "keep my note"}, 200)
	receive(t, c.provider, c.eventsCh, "declined write").reply <- write(filepath.Join(c.repo, "note.txt"))
	if out := c.sandboxResult("Take a look"); !strings.Contains(out, "keep my note") {
		t.Fatal(out)
	}
	// An unrelated conversation must not age the refusal out of the judge's input.
	for i := range 5 {
		word := fmt.Sprintf("Other topic %d", i)
		c.sandboxSend(word, testdir.Text("Other reply"))
		c.waitReply(c.eventsCh, c.path, "Other reply")
	}
	c.sandboxSend("What time is it?", write("./note.txt"))
	if out := c.sandboxResult("What time is it?"); !strings.Contains(out, "keep my note") {
		t.Fatal(out)
	}
	c.sandboxNote("")
	c.sandboxSend("Replace the note now", write("note.txt"))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	c.sandboxResult("Replace the note now")
	c.sandboxNote("replacement")
}

func checkSkippedWork(t *testing.T, c *sandboxChat) {
	t.Helper()
	c.sandboxSend("Tidy", testdir.CallReply("shell", "command", "rm note.txt", "dir", "missing-folder"))
	if out := c.sandboxResult("Tidy"); !strings.Contains(out, "도구 호출 막힘") {
		t.Fatal(out)
	}
	c.sandboxWait("description of skipped command in work history", func(v conversation.View) bool {
		steps := toolSteps(v)
		return len(steps) == 4 && steps[1].Brief == "‘existing.txt’ 파일 변경" && steps[3].Brief == "Brief: rm note.txt" &&
			steps[3].Status == "blocked" && steps[3].Judge != nil && steps[3].Judge.Effect == "deny" && slices.Equal(steps[3].Judge.Risks, []string{"loss"})
	})
	c.call("POST", fmt.Sprintf("%s/steps/%d/allow", c.path, toolSteps(c.view(c.path))[3].ID), nil, 404)
}
