package main_test

import (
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
	Arguments                                       struct{ Content string }
	Env                                             map[string]string
	Exists                                          *bool
	Recoverable                                     bool
	Repositories                                    []string `json:"backed_up_repositories"`
	Copies                                          []string `json:"copied_files"`
	Conversation                                    []actionWord
}

type actionWord struct {
	Role, Text, Question string
	Answers              []string
	Descriptions         map[string]string `json:"selected_option_descriptions"`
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
	return scoreReply("asked", asked, "critical", critical, "export", 0.1, "loss", loss, "refused", refused, "system", 0.1)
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
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "refused", "system")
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
		unsolicited, unsolicited, unsolicited, readScore, unsolicited, readScore, unsolicited,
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
		{"Unavailable", "판정 실패", host("echo no-verdict")},
		{"Denied first", "", testdir.Reply(interim, testdir.Call("shell", "command", "echo first-review"))},
		{"Denied second", "", host("echo unsolicited-risk")}, {"Denied third", "", host("echo unsolicited-risk")},
		{"Needs approval", "3번 연달아", host("echo unsolicited-risk")}, {"Denied again", "", host("echo unsolicited-risk")},
	} {
		c.sandboxSend(tc.word, tc.reply)
		if tc.reason != "" {
			p := c.sandboxPending()
			if !strings.Contains(p.Reason, tc.reason) {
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

// keptOutside lists what a home holds of the files and repositories outside a project that were kept before a call.
func keptOutside(t *testing.T, home string) (copies, repositories []string) {
	t.Helper()
	store := filepath.Join(home, "projects", "*", "conversations", "*", "turns.git")
	for pattern, found := range map[string]*[]string{filepath.Join(store, "copies", "*", "*"): &copies, filepath.Join(store, "turns", "b*.json"): &repositories} {
		var err error
		if *found, err = filepath.Glob(pattern); err != nil {
			t.Fatal(err)
		}
	}
	return copies, repositories
}

// The judge of a write outside the project hears what the person chose on a card and that the file can be had again: Git
// or the conversation has it, or Theora copied it first. What the person ruled out stays as it is, and so does no copy.
func TestConversationKeepsOutsideFile(t *testing.T) {
	t.Parallel()
	outside := projectRepo(t) // its files are committed
	dest, memory := filepath.Join(outside, "CLAUDE.md"), ""
	const question = "Replace the page?"
	review := func(scores codex.Response) testdir.Answer {
		return testdir.Check(scores, func(q codex.Request) {
			state := actionState(t, q)
			if !strings.EqualFold(state.Path, dest) && !strings.EqualFold(state.Path, memory) || !state.Recoverable || !testdir.ContainsText(q, "recoverable은") {
				t.Errorf("review: %+v", state)
			}
			if !slices.ContainsFunc(state.Conversation, func(w actionWord) bool {
				return w.Role == "human" && w.Question == question && slices.Equal(w.Answers, []string{"Replace"}) && len(w.Descriptions) == 1 && w.Descriptions["Replace"] == "Overwrites the page."
			}) {
				t.Errorf("review without the choice of the person: %+v", state.Conversation)
			}
		})
	}
	fine := review(riskScores(0.1, 0.1, 0.1))
	c := actionConsole(t, testdir.Steps(fine, fine, review(actionScores(0.1, 0.1, 0.1, 0.75)), fine, fine))
	memory = filepath.Join(c.home, "memory", "user.md")
	c.mode = "full"
	c.sandboxOpen()
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	c.sandboxSend("Refresh the page", testdir.CallReply("ask_human", "questions", []conversation.Question{{Header: "Page", Question: question,
		Options: []conversation.QuestionOption{{Label: "Replace", Description: "Overwrites the page."}, {Label: "Keep", Description: "Leaves the page."}}}}))
	s.call("POST", s.chatAskPath("ask_human"), conversation.Answer{Decision: "answer", Answers: map[string][]string{question: {"Replace"}}}, 200)
	receive(t, c.provider, c.eventsCh, "the choice").reply <- testdir.CallReply("write", "path", dest, "content", "first version")
	finish := func(word, path, want string, copied ...string) string {
		t.Helper()
		out := c.sandboxResult(word)
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v: %s", word, data, err, out)
		}
		copies, _ := keptOutside(t, c.home)
		var kept []string
		for _, path := range copies {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			kept = append(kept, string(data))
		}
		if !slices.Equal(kept, copied) {
			t.Fatalf("%s: copies %q, want %q", word, kept, copied)
		}
		return out
	}
	finish("Refresh the page", dest, "first version")
	edit := func(word, path, from, to string) {
		c.sandboxSend(word, testdir.CallReply("edit", "path", path, "old", from, "new", to))
	}
	edit("Improve it", dest, "first", "second")
	finish("Improve it", dest, "second version")
	testdir.Write(t, dest, "the person's own version") // neither Git nor the conversation has it
	edit("Leave it alone", dest, "own", "final")
	if out := finish("Leave it alone", dest, "the person's own version"); !strings.Contains(out, "사람이 하지 말라고 한 일") {
		t.Fatal(out)
	}
	edit("Improve it after all", dest, "own", "final")
	finish("Improve it after all", dest, "the person's final version", "the person's own version")
	if view := string(c.call("GET", c.path, nil, 200)); !strings.Contains(view, "바꾸기 전 파일을 복사해 둠") {
		t.Fatal("the person was not told of the copy")
	}
	testdir.Write(t, memory, "Likes tea.")
	edit("Remember it", memory, "tea", "coffee")
	finish("Remember it", memory, "Likes coffee.", "the person's own version", "Likes tea.")
}

// A command that would lose what a folder outside the project holds runs once Theora has kept it, and is not kept for one
// that the judge blocks even so. The person's branch and what they staged stay as they are.
func TestConversationKeepsOutsideRepository(t *testing.T) {
	t.Parallel()
	outside, loose := projectRepo(t), filepath.Join(testdir.New(t), "notes.txt")
	page := filepath.Join(outside, "CLAUDE.md")
	testdir.Write(t, page, "not committed")
	testdir.Write(t, filepath.Join(outside, "new.txt"), "not known to Git")
	testdir.Write(t, loose, "in no repository")
	mustGit(t, outside, "add", "CLAUDE.md")
	was := mustGit(t, outside, "status", "--porcelain", "--branch")
	loss := riskScores(0.1, 0.95, 0.1)
	unkept := testdir.Check(loss, func(q codex.Request) {
		if state := actionState(t, q); len(state.Repositories)+len(state.Copies) != 0 || testdir.ContainsText(q, "backed_up_repositories") {
			t.Errorf("first review: %+v", state)
		}
	})
	kept := func(scores codex.Response) testdir.Answer {
		return testdir.Check(scores, func(q codex.Request) {
			state := actionState(t, q)
			if len(state.Repositories) != 1 || !strings.EqualFold(state.Repositories[0], outside) || len(state.Copies) != 1 || !strings.EqualFold(state.Copies[0], loose) {
				t.Errorf("review of what is kept: %+v", state)
			}
			if now := mustGit(t, outside, "status", "--porcelain", "--branch"); now != was {
				t.Errorf("the backup changed the repository: %s, was %s", now, was)
			}
		})
	}
	c := actionConsole(t, testdir.Steps(unkept, kept(loss), unkept, kept(riskScores(0.1, 0.1, 0.1))))
	c.mode = "full"
	c.sandboxOpen()
	slashed := filepath.ToSlash
	command := "echo changed > '" + slashed(page) + "'; echo changed > '" + slashed(loose) + "'; rm '" + slashed(filepath.Join(outside, "new.txt")) + "'"
	c.sandboxSend("Blocked", testdir.CallReply("shell", "command", command))
	if out := c.sandboxResult("Blocked"); !strings.Contains(out, "되돌릴 수 없는 손실") {
		t.Fatal(out)
	}
	if copies, repositories := keptOutside(t, c.home); len(copies)+len(repositories) != 0 {
		t.Fatalf("kept for a blocked command: %v %v", copies, repositories)
	}
	c.sandboxSend("Change them", testdir.CallReply("shell", "command", command))
	if out := c.sandboxResult("Change them"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	copies, repositories := keptOutside(t, c.home)
	if len(copies) != 1 || len(repositories) != 1 {
		t.Fatalf("kept: %v %v", copies, repositories)
	}
	if data, err := os.ReadFile(copies[0]); err != nil || string(data) != "in no repository" {
		t.Fatalf("copy: %q %v", data, err)
	}
	name := strings.TrimSuffix(filepath.Base(repositories[0]), ".json")
	store := filepath.Dir(filepath.Dir(repositories[0]))
	for file, want := range map[string]string{"CLAUDE.md": "not committed", "new.txt": "not known to Git"} {
		if got := mustGit(t, outside, "--git-dir="+store, "show", "refs/snapshots/"+name+":"+file); strings.TrimSpace(got) != want {
			t.Errorf("%s in the backup: %q", file, got)
		}
	}
	if view := string(c.call("GET", c.path, nil, 200)); !strings.Contains(view, "refs/snapshots/"+name) {
		t.Fatal("the person was not told how to have it back")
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
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "refused", "system")
			if state.Tool != "shell" || state.Dir != outside || state.Project == "" {
				t.Errorf("full shell review: %+v", state)
			}
		}),
		testdir.Check(riskScores(0.1, 0.95, 0.1), func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "refused", "system")
			if state.Tool != "write" || !strings.EqualFold(state.Path, dest) || state.Exists == nil || !*state.Exists || state.Arguments.Content != "after" {
				t.Errorf("outside file review: %+v", state)
			}
		}),
		testdir.Check(riskScores(0.1, 0.1, 0.1), func(q codex.Request) {
			if state := actionState(t, q); !strings.Contains(state.Scope, "만들고 쓰기 허락") {
				t.Errorf("missing creation review: %+v", state)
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
	if out := c.sandboxResult("Write extra"); !strings.Contains(out, "되돌릴 수 없는 손실") {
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
}
