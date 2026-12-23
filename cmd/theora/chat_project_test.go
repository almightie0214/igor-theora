package main_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A conversation started without a project works in an empty Git repository of its own, outside every project.
// Asked to change a file in another folder, it writes there after the person allows it. Deleting the
// archived conversation for good deletes its folder.
func TestChatPlayground(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	other := projectRepo(t)
	cover := filepath.Join(other, "cover.txt")
	testdir.Write(t, cover, "blue cover")
	const ask = "Make the cover in the other project green."
	steps := testdir.Steps(
		testdir.Check(testdir.Text("Ready."), func(q codex.Request) {
			if !strings.Contains(q.Instructions, "프로젝트 없이 시작했다") {
				t.Error("the assistant was not told it works without a project")
			}
		}),
		testdir.Fixed(testdir.CallReply("write", "path", cover, "content", "green cover")),
		testdir.Fixed(testdir.Text("Changed.")))
	s := chatOpen(t, home, profile, "", steps)
	view := s.view(s.path)
	if !view.Playground || !config.IsPlayground(profile, view.Repo) {
		t.Fatalf("playground conversation: %+v", view.Conversation)
	}
	if info, err := os.Stat(filepath.Join(view.Repo, ".git")); err != nil || !info.IsDir() {
		t.Fatal("the playground is not a Git repository", err)
	}
	var projects []struct{ Repo string }
	s.get("/api/projects", &projects)
	if slices.ContainsFunc(projects, func(p struct{ Repo string }) bool { return config.IsPlayground(profile, p.Repo) }) {
		t.Fatal("a playground listed as a project", projects)
	}
	s.sendMessage(s.path, ask)
	waitConsole(t, s.events, "permission to write in the other project", func() bool {
		p := s.view(s.path).Pending
		if p == nil {
			return false
		}
		if p.Action != "write" {
			t.Fatal(p)
		}
		s.call("POST", s.path+"/asks/"+p.ID, map[string]string{"decision": "allow_once"}, 200)
		return true
	})
	s.chatAnswer(ask, "Changed.")
	if data, err := os.ReadFile(cover); err != nil || string(data) != "green cover" {
		t.Fatalf("cover = %q: %v", data, err)
	}
	s.call("POST", s.path+"/archive", nil, 200)
	if _, err := os.Stat(view.Repo); err != nil {
		t.Fatal("archiving removed the playground", err)
	}
	s.call("POST", "/api/archives/delete", map[string][]string{"ids": {view.ID}}, 200)
	if _, err := os.Stat(view.Repo); !os.IsNotExist(err) {
		t.Fatal("deleting the conversation left its playground", err)
	}
}

// Project references suggest relative paths, never the contents of links or generated folders.
func TestChatProjectFiles(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	repo := testdir.New(t)
	for _, path := range []string{"web/Chat.tsx", "web/Sidebar.tsx", "Chat/index.ts", "a/MyChat.go", "a/OtherChat/n.go"} {
		testdir.Write(t, filepath.Join(repo, path), "example")
	}
	for _, dir := range []string{".git", "node_modules", ".theora", "dist", ".vite", ".next", "vendor", "__pycache__", ".venv"} {
		testdir.Write(t, filepath.Join(repo, "web", dir, "Chat.js"), "ignored")
	}
	linkFolder(t, filepath.Join(repo, "linked"), filepath.Join(repo, "web"))
	c := startConsole(t, home, profile, "")
	const endpoint = "/api/projects/files?repo="
	find := func(q string) []string {
		t.Helper()
		var result struct{ Files []conversation.ProjectFile }
		c.get(endpoint+url.QueryEscape(repo)+"&q="+url.QueryEscape(q), &result)
		if result.Files == nil {
			t.Fatal("missing file list")
		}
		var paths []string
		for _, file := range result.Files {
			name := file.Path
			if file.Dir {
				name += "/"
			}
			paths = append(paths, name)
		}
		return paths
	}
	if got := find("cHaT"); !slices.Equal(got, []string{"Chat/", "web/Chat.tsx", "Chat/index.ts", "a/MyChat.go", "a/OtherChat/", "a/OtherChat/n.go"}) {
		t.Fatalf("ranked matches: %v", got)
	}
	if got := find(`WEB\s`); !slices.Equal(got, []string{"web/Sidebar.tsx"}) {
		t.Fatalf("path match: %v", got)
	}
	if got := find("missing"); len(got) != 0 {
		t.Fatal(got)
	}
	if got := find(""); len(got) != 9 || !slices.Equal(got[:3], []string{"Chat/", "a/", "web/"}) {
		t.Fatalf("unfiltered paths: %v", got)
	}
	for i := range 51 {
		testdir.Write(t, filepath.Join(repo, fmt.Sprintf("result-%02d", i)), "match")
	}
	if got := find("result"); len(got) != 50 || got[49] != "result-49" {
		t.Fatalf("limited results: %v", got)
	}
	for _, bad := range []string{"", "web", filepath.Join(repo, "missing"), filepath.Join(repo, "web", "Chat.tsx"), filepath.Join(profile, ".theora", "secrets")} {
		c.call("GET", endpoint+url.QueryEscape(bad), nil, 400)
	}
}

// A foreground command stays visible until the process exits, even before the model replies.
func TestChatToolActivity(t *testing.T) {
	t.Parallel()
	started, more, finish := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	callback := testdir.Server(t, func(_ http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		waits := finish
		if r.URL.Path == "/more" {
			waits = more
		}
		select {
		case <-r.Context().Done():
		case <-t.Context().Done():
		case <-waits:
		}
	})
	c := actionConsole(t, testdir.Fixed(riskScores(0.1, 0.1, 0.1)))
	c.mode = "full"
	testdir.Write(t, filepath.Join(c.repo, "check.cjs"), fmt.Sprintf(`const http = require("node:http");
console.log("starting\n\x1b[32mchecks 2/5\x1b[0m");
http.get(%[1]q + "/more", res => {
  res.resume();
  console.log("가나다 ".repeat(40000));
  http.get(%[1]q + "/end", res => res.resume());
});`, callback))
	c.sandboxOpen()
	c.sandboxSend("Check the project", testdir.CallReply("shell", "command", "node check.cjs"))
	nextEvent(t, c.eventsCh, "sandbox", filepath.Base(c.path))
	receive(t, started, c.eventsCh, "running command")
	startedAt := c.view(c.path).WorkingSince
	nextEvent(t, c.eventsCh, "command_output", "checks 2/5")
	v := c.view(c.path)
	if startedAt.IsZero() || !v.WorkingSince.Equal(startedAt) || v.Command == nil || v.Command.Line != "node check.cjs" || v.Command.Last != "checks 2/5" {
		t.Fatalf("running: %+v", v.Progress)
	}
	address := "ws" + strings.TrimPrefix(c.base, "http") + c.path + "/background/" + strconv.FormatUint(v.Command.N, 10) + "/ws?run=" + v.Run
	output := dialScreen(t, c.testConsole, address)
	output.wait(regexp.MustCompile(`^starting\nchecks 2/5\n$`))
	// A line longer than what is kept is cut at a letter.
	close(more)
	receive(t, started, c.eventsCh, "the long line")
	nextEvent(t, c.eventsCh, "command_output", "가나다 가나다")
	dialScreen(t, c.testConsole, address).wait(regexp.MustCompile(`^[ 가나다]+\n$`))
	close(finish)
	if why := output.waitEnd(); why != "끝남 · 종료 코드 0" {
		t.Errorf("end of the live output %q", why)
	}
	c.sandboxWait("command to end", func(v conversation.View) bool {
		return v.Command == nil && (v.Status == "idle" || v.WorkingSince.Equal(startedAt))
	})
	if out := c.sandboxResult("Check the project"); !strings.Contains(out, "exit_code=0") || !strings.Contains(out, "starting") || !strings.Contains(out, "checks 2/5") {
		t.Fatal(out)
	}
	c.sandboxWait("finished reply", func(v conversation.View) bool { return v.Status == "idle" && v.WorkingSince.IsZero() })
}

// Behavior 8: asking for a phrase in the project gets an answer naming the file that contains it.
func TestSRTChatFindPhrase(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "notes", "release.txt"), "The proof uses spruce ink.")
	const q = "Where is spruce ink mentioned?"
	search := testdir.Call("search", "pattern", "spruce ink")
	s := chatStart(t, repo, testdir.Steps(testdir.Fixed(testdir.Text("Ready.")),
		testdir.Fixed(testdir.Reply(search)),
		testdir.Check(testdir.Text("Look in notes/release.txt"), func(req codex.Request) {
			out := testdir.ToolOutput(req, search.CallID)
			for line := range strings.SplitSeq(out, "\n") {
				path, _, ok := strings.Cut(line, ":")
				if ok && path == "notes/release.txt" && strings.Contains(line, "spruce ink") {
					return
				}
			}
			t.Errorf("missing matching path and phrase: %s", out)
		})))
	s.sendMessage(s.path, q)
	s.chatAnswer(q, "notes/release.txt")
}

// Behavior 9: requested edits change the project file and stale edits report failure while preserving the user's change.
func TestChatEditFile(t *testing.T) {
	t.Parallel()
	repo := projectRepo(t)
	const name = "cover.txt"
	path := filepath.Join(repo, name)
	testdir.Write(t, path, "blue cover")
	provider := make(chatProvider)
	s := chatControlled(t, repo, provider)
	s.call("PUT", s.path+"/mode", map[string]string{"mode": "auto"}, 200)
	edit := func(old, next string) codex.Response {
		return testdir.CallReply("edit", "path", name, "old", old, "new", next)
	}
	checkFile := func(want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("cover = %q, want %q: %v", got, want, err)
		}
	}
	const first = "Change the blue cover to green."
	s.sendMessage(s.path, first)
	receive(t, provider, s.events, "conversation request").reply <- edit("blue", "green")
	receive(t, provider, s.events, "conversation request").reply <- testdir.Text("Done.")
	s.chatFinish(first)
	checkFile("green cover")
	const second = "Change the green cover to yellow."
	s.sendMessage(s.path, second)
	pending := receive(t, provider, s.events, "conversation request")
	testdir.Write(t, path, "hand-painted cover")
	pending.reply <- edit("green", "yellow")
	result := receive(t, provider, s.events, "conversation request")
	if out := testdir.ToolOutput(result.input, ""); !strings.Contains(out, "error:") {
		t.Fatalf("stale edit result: %s", out)
	}
	result.reply <- testdir.Text("The edit failed.")
	s.chatAnswer(second, "failed")
	checkFile("hand-painted cover")

	const third = "Update both the title and the credit."
	testdir.Write(t, path, "draft\nblue cover\nby the author\nend")
	s.sendMessage(s.path, third)
	next := receive(t, provider, s.events, "conversation request")
	for _, name := range []string{"search", "read", "edit", "write", "shell", "shell_output", "shell_stop", "recall"} {
		if !testdir.HasTool(next.input, name) {
			t.Errorf("missing conversation tool %s", name)
		}
	}
	find := testdir.Call("search", "pattern", "blue cover", "glob", "cover.txt")
	lines := testdir.Call("read", "path", name, "start_line", 2, "end_line", 3)
	next.reply <- testdir.Reply(find, lines)
	next = receive(t, provider, s.events, "search and lines")
	if !strings.Contains(testdir.ToolOutput(next.input, find.CallID), "cover.txt:2:") {
		t.Error("search did not locate the matching line")
	}
	if out := testdir.ToolOutput(next.input, lines.CallID); !strings.HasPrefix(out, "2:blue cover\n3:by the author\n") || strings.Contains(out, "4:end") {
		t.Errorf("unexpected line selection: %q", out)
	}
	batch := func(credit string) codex.Response {
		return testdir.CallReply("edit", "path", name, "edits", []map[string]string{
			{"old": "blue", "new": "green"}, {"old": credit, "new": "the editor"},
		})
	}
	next.reply <- batch("wrong name")
	next = receive(t, provider, s.events, "failed batch")
	if !strings.Contains(testdir.ToolOutput(next.input, ""), "error:") {
		t.Error("missing failed edit result")
	}
	checkFile("draft\nblue cover\nby the author\nend")
	next.reply <- batch("the author")
	receive(t, provider, s.events, "successful batch").reply <- testdir.Text("Updated.")
	view := s.chatFinish(third)
	checkFile("draft\ngreen cover\nby the editor\nend")
	checkEditSteps(s, view)
	for _, item := range view.Items {
		if item.Kind == "human" && item.Text == third && item.Restorable {
			s.call("POST", fmt.Sprintf("%s/turns/%d/restore", s.path, item.Seq), nil, 200)
			checkFile("draft\nblue cover\nby the author\nend")
			return
		}
	}
	t.Fatal("missing restore action for the batch edit")
}

// Behavior: each call of a reply says what it did, and opened it shows what came out: the lines read, the
// place found and the lines changed, without the marks Theora adds for the model.
func checkEditSteps(s *chatSession, v conversation.View) {
	s.t.Helper()
	calls := toolSteps(v)
	checkSaid(s.t, calls, "edit cover.txt · +1 -1", "edit cover.txt · failed", "search blue cover · 1 found", "read cover.txt · 2-3", "edit cover.txt · failed", "edit cover.txt · +2 -2")
	for _, c := range calls {
		if c.Start.IsZero() || c.End.Before(c.Start) {
			s.t.Errorf("times of a call: %+v", c)
		}
	}
	read, batch := calls[3], calls[5]
	if d := s.toolStep(s.path, read.ID); d.Output != "2:blue cover\n3:by the author\n" {
		s.t.Errorf("read output: %q", d.Output)
	}
	if d := s.toolStep(s.path, batch.ID); d.Patch != "@@ -1,4 +1,4 @@\n draft\n-blue cover\n-by the author\n+green cover\n+by the editor\n end\n\\ No newline at end of file\n" {
		s.t.Errorf("patch: %q", d.Patch)
	}
	s.call("GET", s.path+"/steps/1", nil, 404)
}

// Behavior 13: after a long conversation is compacted, an answer still follows the earlier instruction.
func TestSRTChatRecallAfterCompaction(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const rule = "Always sign proofs in violet."
	const question = "What ink should I sign with?"
	const remembered = "Proof signatures use violet ink."
	home, profile := configuredHome(t)
	settings, err := config.ReadRoles(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, targets := range settings.All() {
		for i := range targets {
			targets[i].ContextWindow = 2000
		}
	}
	if err := config.SaveRoles(home, settings); err != nil {
		t.Fatal(err)
	}
	review := "Review the accumulated proofs.\n" + strings.Repeat("One linen cover and two folded sheets per copy.\n", 180)
	reviewed := testdir.Text("Review complete.")
	reviewed.Usage.Input = 1850
	shortened := testdir.Text("Use violet.")
	shortened.Usage.Input = 420
	s := chatOpen(t, home, profile, projectRepo(t), testdir.Steps(
		testdir.Fixed(testdir.Text("Understood.")), testdir.Fixed(testdir.Text("Understood.")), testdir.Fixed(reviewed),
		testdir.Check(testdir.Text("{\"plan\":\"\",\"remaining\":[],\"findings\":[],\"blockers\":[],\"discarded\":[],\"decisions\":[\"Proof signatures use violet ink.\"],\"title\":\"Proofs\",\"decision\":\"Ink selected\",\"history\":\"The editor chose a signature ink.\",\"instructions\":[]}"), func(req codex.Request) {
			if !testdir.HasMessage(req, "user", rule) {
				t.Error("compaction did not receive the earlier instruction")
			}
		}),
		testdir.Check(shortened, func(req codex.Request) {
			if !slices.ContainsFunc(req.Items, func(item codex.Item) bool { return strings.Contains(item.Text, remembered) }) {
				t.Error("the compacted request lost the signature preference")
			}
		})))
	s.sendMessage(s.path, rule)
	s.chatFinish(rule)
	s.sendMessage(s.path, review)
	s.chatFinish(review)
	s.sendMessage(s.path, question)
	s.chatAnswer(question, "violet")
	checkCompactionLine(t, s, 1850, 420, remembered)
}

// checkCompactionLine reads the line a compaction leaves in the conversation, and what it kept.
func checkCompactionLine(t *testing.T, s *chatSession, from, to int, kept string) {
	t.Helper()
	items := s.view(s.path).Items
	at := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "compact" })
	if at < 1 || items[at-1].Kind != "human" || items[at+1].Kind != "assistant" {
		t.Fatalf("no compaction line between the question and its answer: %+v", items)
	}
	if size := items[at].Compacted; size.From != from || size.To == nil || *size.To != to {
		t.Fatalf("compaction sizes %+v", size)
	}
	var memo struct{ Decisions []string }
	s.get(s.path+"/compactions/"+strconv.FormatInt(items[at].ID, 10), &memo)
	if !slices.Equal(memo.Decisions, []string{kept}) {
		t.Fatal(memo)
	}
}

// Behavior 17: a new conversation answers using the preference remembered for that project.
func TestSRTChatRememberPreference(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	other := projectRepo(t)
	const linen = "Use linen covers."
	const paper = "Use paper covers."
	const remember = "Remember the project preference: "
	const question = "What covers do we prefer here?"
	home, profile := configuredHome(t)
	remembered := func(preference string) testdir.Answer {
		return func(_ *http.Request, req codex.Request) (codex.Response, error) {
			for _, item := range req.Items {
				for line := range strings.SplitSeq(item.Text, "\n") {
					if path, ok := strings.CutPrefix(line, "프로젝트 기억 경로 "); ok && path != "" {
						return testdir.CallReply("write", "path", path, "content", preference), nil
					}
				}
			}
			t.Errorf("request to remember %q omitted the project memory path", preference)
			return codex.Response{}, &testdir.HTTPError{Status: http.StatusBadRequest, Body: "missing project memory path"}
		}
	}
	s := chatOpen(t, home, profile, repo, testdir.Steps(
		testdir.Fixed(testdir.Text("Ready.")), remembered(linen), testdir.Fixed(testdir.Text("Ready.")),
		remembered(paper), testdir.Fixed(testdir.Text("Ready.")),
		testdir.Check(testdir.Text("Linen covers."), func(req codex.Request) {
			if !testdir.ContainsText(req, linen) || testdir.ContainsText(req, paper) {
				t.Error("new conversation did not receive its own project preference")
			}
		})))
	approve := func() {
		waitConsole(t, s.events, "permission to update memory", func() bool {
			p := s.view(s.path).Pending
			if p == nil {
				return false
			}
			if p.Action != "write" {
				t.Fatal(p)
			}
			s.call("POST", s.path+"/asks/"+p.ID, map[string]string{"decision": "allow_once"}, 200)
			return true
		})
	}
	s.sendMessage(s.path, remember+linen)
	approve()
	s.chatFinish(remember + linen)
	s.path = s.createConversation(other, remember+paper)
	approve()
	s.chatFinish(remember + paper)
	s.path = s.createConversation(repo, question)
	s.chatAnswer(question, "Linen")
}

func TestChatRecallMissingWord(t *testing.T) {
	t.Parallel()
	missing := testdir.Call("recall", "word", "absent-wintergreen")
	previous := testdir.Call("recall", "word", "압축한 대화가 없습니다")
	envelope := testdir.Call("recall", "word", "function_call_output")
	s := chatStart(t, testdir.New(t), testdir.Steps(
		testdir.Check(testdir.Reply(missing), func(q codex.Request) {
			for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
				if !testdir.ContainsText(q, name+" 파일 없음; 읽을 필요 없음") {
					t.Errorf("missing notice for %s", name)
				}
			}
			if strings.Contains(q.Instructions, `config\language.json`) || !testdir.ContainsText(q, "언어 ") {
				t.Error("expected the language in the opening request")
			}
		}),
		testdir.Fixed(testdir.Reply(previous, envelope)),
		testdir.Check(testdir.Text("Ready."), func(q codex.Request) {
			for _, c := range []codex.Item{missing, previous, envelope} {
				if out := testdir.ToolOutput(q, c.CallID); !strings.HasPrefix(out, "일치하는 기록이 없습니다. 아직 압축한 대화가 없습니다.") {
					t.Errorf("recall %s: %q", c.Arguments, out)
				}
			}
		})))
	s.chatAnswer("Hello", "Ready.")
}
