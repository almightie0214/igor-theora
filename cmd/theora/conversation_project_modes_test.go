package main_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestConversationInheritsLatestDefaults(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) {
		return testdir.Text("Ready."), nil
	})
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	defaults := func(want string, target *config.Target) {
		t.Helper()
		var next struct {
			Mode  string
			Model *config.Target
		}
		c.get("/api/conversations/defaults", &next)
		if !reflect.DeepEqual(next.Model, target) {
			t.Fatalf("unexpected defaults: %+v", next.Model)
		}
		if next.Mode != want {
			t.Fatalf("next mode = %q, want %q", next.Mode, want)
		}
	}
	open := func(repo, chosen, want string) string {
		t.Helper()
		path := c.createConversationWithMode(repo, "Hello", chosen)
		c.waitReply(events, path, "Ready.")
		if got := c.view(path).Mode; got != want {
			t.Fatalf("%s mode = %q, want %q", path, got, want)
		}
		return path
	}

	defaults("default", nil)
	const settings = "/api/sandbox/settings"
	var sandbox struct {
		Seconds int `json:"idle_seconds"`
	}
	c.get(settings, &sandbox)
	if sandbox.Seconds != 600 {
		t.Fatal(sandbox)
	}
	c.call("PUT", settings, map[string]int{"idle_seconds": 0}, 400)
	c.call("PUT", settings, map[string]int{"idle_seconds": 35}, 200)
	firstRepo, otherRepo := projectRepo(t), projectRepo(t)
	c.call("POST", "/api/conversations", map[string]string{"repo": firstRepo, "text": "Hello"}, 400)
	first := open(firstRepo, "", "default")
	c.call("PUT", first+"/model", map[string]string{}, 400)
	chat := config.Target{Provider: "openai", Model: "chat", Effort: "low"}
	open(firstRepo, "full", "full")
	c.call("PUT", first+"/mode", map[string]string{"mode": "edit"}, 400)
	c.call("PUT", first+"/mode", map[string]string{"mode": "auto"}, 200)
	defaults("full", &chat)
	last := open(otherRepo, "", "full")
	c.call("PUT", last+"/mode", map[string]string{"mode": "auto"}, 200)
	tiered := config.Target{Provider: "openai", Model: "review", Effort: "high", ServiceTier: "priority"}
	c.call("PUT", last+"/model", tiered, 200)
	defaults("auto", &tiered)
	other := config.Target{Provider: "openai", Model: "other", Effort: "low"}
	c.call("PUT", last+"/model", other, 200)
	defaults("auto", &other)
	toggle := func(used bool) {
		c.call("PUT", usedModelsPath, map[string]any{"models": []config.ModelName{{Provider: other.Provider, Model: other.Model}}, "used": used}, 200)
	}
	toggle(false)
	defaults("auto", nil)
	checkUnavailableChat(t, c, last, otherRepo, other)
	toggle(true)
	defaults("auto", &other)

	c.stop()
	c = startConsole(t, home, profile, model)
	c.waitCleanup()
	c.get(settings, &sandbox)
	if sandbox.Seconds != 35 {
		t.Fatal(sandbox)
	}
	c.call("POST", last+"/archive", nil, 200)
	defaults("full", &chat)
	c.call("DELETE", "/api/accounts/openai", nil, 200)
	defaults("full", nil)
	checkUnavailableChat(t, c, first, firstRepo, chat)
}

func checkUnavailableChat(t *testing.T, c *testConsole, path, repo string, target config.Target) {
	t.Helper()
	for _, reason := range [][]byte{
		c.call("POST", "/api/conversations", map[string]any{"repo": repo, "model": target, "text": "Hello"}, 400),
		c.call("PUT", path+"/model", target, 400),
	} {
		if !strings.Contains(string(reason), "대화에 쓸 수 없습니다") {
			t.Fatal(string(reason))
		}
	}
	if got := c.view(path).Model; got != (config.ChatTarget{Target: target}) {
		t.Fatalf("current model %v, want %v", got, target)
	}
}

func TestSRTConversationRestoresFilesWithoutGit(t *testing.T) {
	t.Parallel()
	// The registered Task runs its checks in srt.
	testdir.SRT(t)
	home, profile := configuredHome(t)
	base := testdir.New(t)
	config := filepath.Join(base, "git-config")
	testdir.Write(t, config, repoInitIdentity)
	repo := filepath.Join(base, "plain-folder")
	const contract = "Use the project draft.\r\nKeep the index ordered."
	const draft, added, folder = "README.md", "Main.java", "notes"
	testdir.Write(t, filepath.Join(repo, "AGENTS.md"), contract)
	testdir.Write(t, filepath.Join(repo, draft), "before")
	if err := os.Mkdir(filepath.Join(repo, folder), 0700); err != nil {
		t.Fatal(err)
	}

	provider, reviewer := make(chatProvider), make(chatProvider)
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{
		"chat":   provider.chatServe,
		"review": reviewer.chatServe,
		"planner": func(*http.Request, codex.Request) (codex.Response, error) {
			return codex.Response{}, &testdir.HTTPError{Status: http.StatusBadRequest, Body: "fixture stops after Task registration"}
		},
	}))
	c := startConsole(t, home, profile, model, "GIT_CONFIG_GLOBAL="+config)
	var project struct{ Branch string }
	c.get("/api/projects/branch?repo="+url.QueryEscape(repo), &project)
	if project.Branch != "" {
		t.Fatalf("branch for a folder without Git = %q", project.Branch)
	}
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(repo, "Hello", "full")
	s := &chatSession{testConsole: c, events: events, path: path}
	s.chatReady(provider)

	const edit = "Revise this draft and add a second file."
	c.sendMessage(path, edit)
	req := receive(t, provider, events, edit)
	if !testdir.ContainsText(req.input, contract) {
		t.Fatal("local project contract missing from assistant request")
	}
	// Writing over a folder fails by itself: it leaves the turn's file backups alone.
	folderWrite := testdir.Call("write", "path", folder, "content", "not a file")
	changes := []codex.Item{
		testdir.Call("edit", "path", draft, "old", "before", "new", "revised"),
		folderWrite,
		testdir.Call("write", "path", draft, "content", "after"),
		testdir.Call("write", "path", added, "content", "new file"),
	}
	req.reply <- testdir.Reply(changes...)
	result := receive(t, provider, events, "file tool results")
	for _, change := range changes {
		out := testdir.ToolOutput(result.input, change.CallID)
		line, _, _ := strings.Cut(out, "\n")
		if failed := strings.HasPrefix(line, "error: "); failed != (change.CallID == folderWrite.CallID) || !failed && line != "ok" {
			t.Fatalf("%s: %s", change.Name, out)
		}
	}
	result.reply <- testdir.Text("Draft revised.")
	view := s.chatFinish(edit)
	i := slices.IndexFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == edit })
	if i < 0 || !view.Items[i].Restorable || !view.Items[i].FileRestore {
		t.Fatal("missing file restore action for the edit turn")
	}
	check := func(name, want string) {
		t.Helper()
		entries, err := os.ReadDir(repo)
		if err != nil || !slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == name }) {
			t.Fatalf("directory entry %q missing: %v, %v", name, entries, err)
		}
		data, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q, want %q: %v", name, data, want, err)
		}
	}
	check(draft, "after")
	check(added, "new file")
	first := view.Items[i].Seq
	commentAndCompare(s, provider, draft, added, first)
	c.call("POST", fmt.Sprintf("%s/turns/%d/restore", path, first), nil, 200)
	check(draft, "before")
	if _, err := os.Stat(filepath.Join(repo, added)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created file after restore: %v", err)
	}

	chat := repoInitChat{s, provider, reviewer, repo, contract}
	const missing = "Try registering before the gate definition exists."
	chat.propose(missing)
	if out := chat.resultFor("폴더 루트에 검사 정의"); !strings.Contains(out, "검사를 직접 돌려 확인하지 않아도 된다") {
		t.Fatal(out)
	}
	chat.chatFinish(missing)
	chat.checkPlain()
	testdir.Write(t, filepath.Join(repo, "theora.gate.json"), plainGate)
	chat.checkRefusals(config)
	chat.checkApproval()
	chat.checkChangedContract()
	chat.checkOtherRepositories(base, home)
}

// commentAndCompare sends a line comment with the next words, then reads the change view of
// both turns and of the whole conversation in a folder without Git.
func commentAndCompare(s *chatSession, provider chatProvider, draft, added string, first int) {
	t, c, path, events := s.t, s.testConsole, s.path, s.events
	t.Helper()
	// A line comment goes ahead of the words it was sent with, quoting its line.
	const finish = "Finish the draft."
	comment := map[string]any{"path": draft, "line": 1, "turn": strconv.Itoa(first), "quote": "after", "text": "Make it final."}
	// A removed line keeps its number from before the change and its indentation.
	removed := map[string]any{"path": draft, "line": 1, "turn": "all", "deleted": true, "quote": "  before\n", "text": " Keep its tone. "}
	// Words selected in the chat go as a quote, with or without a comment.
	asked, quoted := map[string]any{"quote": "Draft\nadded.", "text": "Which draft?"}, map[string]any{"quote": "Only quoted."}
	c.call("POST", path+"/messages", map[string]any{"text": finish, "comments": []any{comment, removed, asked, quoted}}, 200)
	c.call("POST", path+"/messages", map[string]any{"text": finish, "comments": []any{map[string]any{"text": "About nothing."}}}, 400)
	sent := fmt.Sprintf("[댓글] %s:1 (변경 턴 %d)\n> `after`\n\nMake it final.\n\n[댓글] %s:1 (변경 대화 전체, 지운 줄)\n> `  before`\n\nKeep its tone.\n\n> Draft\n> added.\n\nWhich draft?\n\n> Only quoted.\n\n%s", draft, first, draft, finish)
	req := receive(t, provider, events, finish)
	if !testdir.ContainsText(req.input, sent) {
		t.Fatalf("assistant request without the comment: %+v", req.input.Items)
	}
	// The turn also fills an empty file: its backup holds empty content.
	testdir.Write(t, filepath.Join(c.view(path).Repo, "empty.txt"), "")
	req.reply <- testdir.Reply(testdir.Call("write", "path", draft, "content", "final"), testdir.Call("write", "path", "empty.txt", "content", "filled"))
	receive(t, provider, events, "final write result").reply <- testdir.Text("Draft final.")
	view := s.chatFinish(sent)
	if last := view.Words[len(view.Words)-1]; !strings.HasPrefix(last.Summary, "[댓글] "+draft) {
		t.Fatalf("outline of the comment: %+v", last)
	}
	// The outline of words that start with a quote is the person's own first line.
	c.call("POST", path+"/messages", map[string]any{"text": "", "comments": []any{asked}}, 200)
	receive(t, provider, events, "Which draft?").reply <- testdir.Text("The draft.")
	if words := s.chatFinish("> Draft\n> added.\n\nWhich draft?").Words; words[len(words)-1].Summary != "Which draft?" {
		t.Fatalf("outline of the quote: %+v", words)
	}
	second := view.Items[slices.IndexFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == sent })].Seq
	checkChanges(t, c, path, strconv.Itoa(first), first, second, added+" +1 -0", draft+" +1 -1")
	checkChanges(t, c, path, strconv.Itoa(second), second, 0, draft+" +1 -1", "empty.txt +1 -0")
	checkChanges(t, c, path, "all", first, 0, added+" +1 -0", draft+" +1 -1", "empty.txt +1 -0")
	checkPatch(t, c, path, "all", "empty.txt", "@@ -0,0 +1,1 @@\n+filled\n\\ No newline at end of file\n")
	checkPatch(t, c, path, strconv.Itoa(first), draft, "@@ -1,1 +1,1 @@\n-before\n\\ No newline at end of file\n+after\n\\ No newline at end of file\n")
	checkPatch(t, c, path, "all", draft, "@@ -1,1 +1,1 @@\n-before\n\\ No newline at end of file\n+final\n\\ No newline at end of file\n")
	checkFileView(t, c, path, draft)
}

// checkFileView opens files the way the console's file links do: a path in the project,
// files outside it, and paths that must not be opened at all.
func checkFileView(t *testing.T, c *testConsole, path, draft string) {
	t.Helper()
	open := func(file string) (got conversation.FileText) {
		t.Helper()
		c.get(path+"/file?path="+url.QueryEscape(file), &got)
		return got
	}
	if got := open(draft); got.Text != "final" || got.Truncated || !filepath.IsAbs(got.Path) {
		t.Fatalf("project file: %+v", got)
	}
	dir := testdir.New(t)
	long := strings.Repeat(strings.Repeat("x", 99)+"\n", 6000)
	testdir.Write(t, filepath.Join(dir, "long.txt"), long)
	testdir.Write(t, filepath.Join(dir, "data.bin"), "a\x00b")
	testdir.Write(t, filepath.Join(dir, "dot.png"), "\x89PNG\r\n")
	if got := open(filepath.Join(dir, "long.txt")); !got.Truncated || got.Size != int64(len(long)) || len(got.Text) != 5242*100 {
		t.Fatalf("long file: size %d, %d bytes shown, truncated %v", got.Size, len(got.Text), got.Truncated)
	}
	if got := open(filepath.Join(dir, "data.bin")); !got.Binary || got.Text != "" {
		t.Fatalf("binary file: %+v", got)
	}
	if got := open(filepath.Join(dir, "dot.png")); got.Image != "data:image/png;base64,iVBORw0K" {
		t.Fatalf("image: %+v", got)
	}
	// Links and junctions are followed to local files only.
	testdir.Write(t, filepath.Join(dir, "sub", "ok.txt"), "linked")
	refused, readable := linkCases(t, dir)
	for _, file := range readable {
		if got := open(file); got.Text != "linked" {
			t.Fatalf("file through a link %s: %+v", file, got)
		}
	}
	for _, file := range append(refused, dir) {
		c.call("GET", path+"/file?path="+url.QueryEscape(file), nil, 400)
	}
}

func (c repoInitChat) checkOtherRepositories(base, home string) {
	t := c.t
	t.Helper()
	start := fileio.NormalizedPath(filepath.Join(base, "projects"))
	a, b, plain := filepath.Join(start, "A"), filepath.Join(start, "B"), filepath.Join(start, "C")
	sub := filepath.Join(b, "chapters")
	testdir.Write(t, filepath.Join(plain, "AGENTS.md"), "Contract C")
	testdir.Write(t, filepath.Join(plain, "theora.gate.json"), plainGate)
	bSource := filepath.Join(base, "b-source")
	for _, seed := range []struct{ repo, contract string }{{a, "Contract A"}, {bSource, "Contract B"}} {
		files := map[string]string{"AGENTS.md": seed.contract, "theora.gate.json": plainGate, "chapters/intro.md": "Introduction"}
		if err := testdir.Seed(seed.repo, files); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := testdir.Git(bSource, "worktree", "add", "--detach", b, "main"); err != nil {
		t.Fatal(err)
	}
	const word = "Register the index in all three projects."
	c.path = c.createConversationWithMode(start, word, "full")
	req := receive(t, c.provider, c.events, word)
	req = c.checkOtherRepoRefusals(req, start, filepath.Join(sub, "intro.md"), home)
	repos := []string{a, b, plain}
	var ids []string
	for i, given := range []string{"A", sub, "C"} {
		var id string
		req, id = c.approveOtherRepo(req, given, repos[i], word, given == "C")
		ids = append(ids, id)
	}
	req.reply <- testdir.Text("Registered the index in all three projects.")
	// The last Task stopped after the turn's last request, so its notice opens a report turn.
	report := receive(t, c.provider, c.events, "report of the last stopped Task")
	if last := report.input.Items[len(report.input.Items)-1]; last.Role != "user" || !strings.HasPrefix(last.Text, ids[2]+" 멈춤") {
		t.Fatalf("report turn opened with %+v", last)
	}
	report.reply <- testdir.Text("The three Tasks stopped before planning.")
	c.checkRegisteredRepositories(c.chatFinish(word), start, repos, ids)
	if out, err := testdir.Git(plain, "show", "HEAD:AGENTS.md"); err != nil || out != "Contract C" {
		t.Fatalf("first commit in %s: %q (%v)", plain, out, err)
	}
}

func proposeOtherRepo(repo string) codex.Response {
	args := []any{"title", "Cross-project index", "base", "main", "outcome", "Publish the index",
		"criteria", []map[string]string{{"text": "The index is complete", "verify": "review"}}, "out_of_scope", []string{"Editing chapters"}}
	if repo != "" {
		args = append(args, "repo", repo, "deny_read", []string{"private"})
	}
	return testdir.CallReply("task_add", args...)
}

func (c repoInitChat) checkOtherRepoRefusals(req chatRequest, start, file, home string) chatRequest {
	t := c.t
	t.Helper()
	for _, failure := range []struct{ repo, message string }{
		{"", "안에 git 저장소가 있어 여기에 저장소를 만들 수 없음 (예: A)"},
		{"missing", filepath.Join(start, "missing")},
		{file, "프로젝트 폴더가 아님: " + file},
		{home, "보호 경로"},
	} {
		req.reply <- proposeOtherRepo(failure.repo)
		req = receive(t, c.provider, c.events, failure.message)
		if out := testdir.ToolOutput(req.input, ""); !strings.HasPrefix(out, "error: ") || !strings.Contains(out, failure.message) {
			t.Fatalf("registration for %q: %q", failure.repo, out)
		}
	}
	return req
}

func (c repoInitChat) approveOtherRepo(req chatRequest, given, repo, word string, init bool) (chatRequest, string) {
	t := c.t
	t.Helper()
	req.reply <- proposeOtherRepo(given)
	judge := receive(t, c.reviewer, c.events, "design review for "+given)
	type designBrief struct {
		Words []string "json:\"human_words\""
	}
	brief, err := testdir.JSONInput[designBrief](judge.input)
	if !testdir.HasTool(judge.input, "verdict") || err != nil || !slices.Equal(brief.Words, []string{word}) {
		t.Fatalf("design review for %s: %+v (%v)", given, judge.input.Items, err)
	}
	judge.reply <- testdir.CallReply("verdict", "missing", []string{})
	ask := taskApprovalCard(c.testConsole, c.events, c.path, "Contract "+filepath.Base(repo))
	repo = fileio.NormalizedPath(repo)
	p := c.view(c.path).Pending
	if p.Spec == nil || p.Spec.Repo != repo || !slices.Equal(p.Spec.DenyRead, []string{filepath.Join(repo, "private")}) {
		t.Fatalf("registration card for %s: %+v", given, p.Spec)
	}
	if init != (p.RepoInit != nil) || p.RepoInit != nil && p.RepoInit.Folder != repo {
		t.Fatalf("repository initialization for %s: %+v", given, p.RepoInit)
	}
	c.call("POST", ask, map[string]string{"decision": "allow_once"}, 200)
	req = receive(t, c.provider, c.events, "registration output for "+given)
	out := testdir.ToolOutput(req.input, "")
	id, _, _ := strings.Cut(out, " ")
	if !strings.HasPrefix(id, "T-") || !strings.Contains(out, id+" 등록, 실행 시작") {
		t.Fatalf("registration for %s: %q", given, out)
	}
	c.checkRegisteredOrigin(id, repo, brief.Words[0])
	c.taskStopped(id)
	return req, id
}

// taskStopped waits for the stop of a Task the current turn registered, so its notice goes with
// the turn's next request instead of opening a report turn after the turn ends.
func (c repoInitChat) taskStopped(id string) {
	c.t.Helper()
	waitConsole(c.t, c.events, id+" stop notice", func() bool {
		return slices.ContainsFunc(c.view(c.path).Items, func(i conversation.Item) bool {
			return i.Kind == "notice" && strings.HasPrefix(i.Text, id+" 멈춤")
		})
	})
}

func (c repoInitChat) checkRegisteredOrigin(id, repo, word string) {
	c.t.Helper()
	var detail store.ConsoleDetail
	c.get("/api/tasks/"+id, &detail)
	if detail.Summary.Repo != repo || detail.Origin == nil ||
		c.path != "/api/conversations/"+detail.Origin.Conversation ||
		len(detail.Origin.Words) != 1 || detail.Origin.Words[0].Body != word || detail.Origin.Words[0].Seq != 1 {
		c.t.Fatalf("registered repository or origin for %s: %s, %+v", repo, detail.Summary.Repo, detail.Origin)
	}
}

func (c repoInitChat) checkRegisteredRepositories(view conversation.View, start string, repos, ids []string) {
	t := c.t
	t.Helper()
	if view.Repo != start || len(view.Tasks) != len(ids) {
		t.Fatalf("reopened conversation: %s, %+v", view.Repo, view.Tasks)
	}
	var projects []store.Project
	c.get("/api/projects", &projects)
	for i, repo := range repos {
		repo = fileio.NormalizedPath(repo)
		if !slices.ContainsFunc(view.Tasks, func(task store.TaskSummary) bool { return task.ID == ids[i] && task.Repo == repo }) ||
			!slices.ContainsFunc(projects, func(p store.Project) bool { return p.Repo == repo }) {
			t.Fatalf("missing %s in conversation or project list", repo)
		}
	}
	// The project worked in last comes first.
	at := func(repo string) int {
		return slices.IndexFunc(projects, func(p store.Project) bool { return p.Repo == fileio.NormalizedPath(repo) })
	}
	if !slices.IsSortedFunc(repos, func(a, b string) int { return at(b) - at(a) }) {
		t.Fatalf("projects not listed by their last use: %+v", projects)
	}
	if _, err := os.Stat(filepath.Join(start, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("start folder .git: %v", err)
	}
}

const plainGate = `{"checks":[{"run":"echo ready"}]}`
const repoInitBranch = "publication"
const repoInitIdentity = "[user]\n\tname = Fixture\n\temail = fixture@localhost\n[core]\n\tautocrlf = true\n"

type repoInitChat struct {
	*chatSession
	provider, reviewer chatProvider
	repo, contract     string
}

func (c repoInitChat) checkPlain() {
	c.t.Helper()
	if _, err := os.Lstat(filepath.Join(c.repo, ".git")); !errors.Is(err, os.ErrNotExist) {
		c.t.Fatalf("project .git before approval: %v", err)
	}
	if tasks := c.view(c.path).Tasks; len(tasks) != 0 {
		c.t.Fatalf("registered Tasks without approval: %+v", tasks)
	}
}

func (c repoInitChat) git(args ...string) string {
	c.t.Helper()
	out, err := testdir.Git(c.repo, args...)
	if err != nil {
		c.t.Fatal(err)
	}
	return out
}

func (c repoInitChat) resultFor(want string) string {
	c.t.Helper()
	r := receive(c.t, c.provider, c.events, want)
	out := testdir.ToolOutput(r.input, "")
	if !strings.Contains(out, want) {
		c.t.Fatalf("tool output = %q, want %q", out, want)
	}
	r.reply <- testdir.Text("Registration request handled.")
	return out
}

func (c repoInitChat) propose(word string) {
	c.t.Helper()
	c.sendMessage(c.path, word)
	receive(c.t, c.provider, c.events, word).reply <- testdir.CallReply("task_add", "title", "Index publication", "base", repoInitBranch,
		"outcome", "Publish the index", "criteria", []map[string]string{{"text": "The index is complete", "verify": "review"}}, "out_of_scope", []string{"Editing chapters"})
}

func (c repoInitChat) ask() string {
	c.t.Helper()
	receive(c.t, c.reviewer, c.events, "design review").reply <- testdir.CallReply("verdict", "missing", []string{})
	return taskApprovalCard(c.testConsole, c.events, c.path, c.contract)
}

func (c repoInitChat) checkRefusals(config string) {
	t := c.t
	t.Helper()
	const deny = "Propose the registration for my review."
	c.propose(deny)
	c.call("POST", c.ask(), map[string]string{"decision": "deny"}, 200)
	c.resultFor("error: 사람이 거부함")
	c.chatFinish(deny)
	c.checkPlain()

	c.propose("Ask me about a new repository.")
	c.ask()
	const words = "Keep the folder as it is."
	c.sendMessage(c.path, words)
	r := receive(t, c.provider, c.events, words)
	if !testdir.HasMessage(r.input, "user", words) || !strings.Contains(testdir.ToolOutput(r.input, ""), "사람이 허락하지 않고 말을 보냄") {
		t.Fatal("a message should close the card and explain the refusal to the assistant")
	}
	r.reply <- testdir.Text("Keeping this folder as it is.")
	c.chatFinish(words)
	c.checkPlain()

	const nested = "Check whether the folder contains another repository."
	deep := filepath.Join(c.repo, "a", "deep", ".git")
	testdir.Write(t, filepath.Join(deep, "HEAD"), "deep")
	marker := filepath.Join(c.repo, "z", ".git")
	testdir.Write(t, marker, "gitdir: ../elsewhere")
	c.propose(nested)
	if out := c.resultFor("error: 안에 git 저장소가 있어 여기에 저장소를 만들 수 없음 (예: z)"); strings.Contains(out, "deep") {
		t.Fatalf("more than the first repository reported: %s", out)
	}
	c.chatFinish(nested)
	c.checkPlain()
	for _, file := range []string{marker, filepath.Join(deep, "HEAD"), deep} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}

	const missingName = "Check my Git author settings."
	testdir.Write(t, config, "[user]\n\temail = fixture@localhost\n")
	c.propose(missingName)
	c.resultFor("git config --global user.name")
	c.chatFinish(missingName)
	c.checkPlain()
	testdir.Write(t, config, repoInitIdentity)

	const broken = "Try registering with an invalid Git commit setting."
	c.propose(broken)
	ask := c.ask()
	testdir.Write(t, config, repoInitIdentity+"[commit]\n\tcleanup = invalid\n")
	c.call("POST", ask, map[string]string{"decision": "allow_once"}, 200)
	c.resultFor("Invalid cleanup mode")
	c.chatFinish(broken)
	c.checkPlain()
	testdir.Write(t, config, repoInitIdentity)
}

func (c repoInitChat) linkOutsideRepo() {
	t := c.t
	t.Helper()
	link := filepath.Join(c.repo, "linked-project")
	other := testdir.New(t)
	testdir.Write(t, filepath.Join(other, ".git", "HEAD"), "linked repository")
	linkFolder(t, link, other)
}

func (c repoInitChat) checkApproval() {
	t := c.t
	t.Helper()
	c.linkOutsideRepo()
	testdir.Write(t, filepath.Join(c.repo, ".gitignore"), "ignored.bin\n")
	testdir.Write(t, filepath.Join(c.repo, "ignored.bin"), strings.Repeat("x", 1000000))
	const register = "Register the index publication as a Task."
	c.propose(register)
	ask := c.ask()
	c.checkPlain()
	c.checkPreview()
	c.call("POST", ask, map[string]string{"decision": "allow_once"}, 200)
	result := receive(t, c.provider, c.events, "registration output")
	out := testdir.ToolOutput(result.input, "")
	if !strings.Contains(out, "등록, 실행 시작") {
		t.Fatalf("registration output: %s", out)
	}
	id, _, _ := strings.Cut(out, " ")
	c.taskStopped(id)
	// The turn also rewrites a file .gitignore names; Git backups still record it.
	result.reply <- testdir.Reply(testdir.Call("write", "path", "README.md", "content", "after registration"),
		testdir.Call("write", "path", "ignored.bin", "content", "rewritten"))
	c.resultFor("ok")
	view := c.chatFinish(register)
	if len(view.Tasks) != 1 || view.Tasks[0].Base != repoInitBranch {
		t.Fatalf("registered Tasks: %+v", view.Tasks)
	}
	var g agentGraph
	c.get(c.path+"/agents", &g)
	if len(g.Tasks) != 1 || g.Tasks[0].ID != view.Tasks[0].ID {
		t.Fatalf("agent graph Tasks of the registering conversation: %+v", g.Tasks)
	}
	c.checkFirstCommit()
	c.checkRestore(register)
}

func (c repoInitChat) checkPreview() {
	c.t.Helper()
	// empty.txt, filled by a turn after the restored one, keeps its content.
	files, size := 6, 1000000+len(c.contract)+len("before")+len("filled")+len("ignored.bin\n")+len(plainGate)
	stage := "폴더의 파일을 첫 커밋으로 담음 · .gitignore가 빼는 파일은 담지 않음"
	if runtime.GOOS == "windows" {
		stage += " · 정션 1개는 담지 않음"
	} else {
		target, err := os.Readlink(filepath.Join(c.repo, "linked-project"))
		if err != nil {
			c.t.Fatal(err)
		}
		files++
		size += len(target)
	}
	setup := c.view(c.path).Pending.RepoInit
	if setup == nil || !strings.EqualFold(setup.Folder, c.repo) || setup.Files != files || setup.Bytes != int64(size) ||
		!slices.Equal(setup.Steps, []string{"이 폴더에 git 저장소를 만듦 (git init, 브랜치 publication)", stage, "원격은 만들지 않음 · push하지 않음"}) {
		c.t.Fatalf("repository preview: %+v", setup)
	}
}

func (c repoInitChat) checkFirstCommit() {
	c.t.Helper()
	files := ".gitignore\nAGENTS.md\nREADME.md\nempty.txt"
	if runtime.GOOS != "windows" {
		files += "\nlinked-project"
		if !strings.HasPrefix(c.git("ls-tree", "HEAD", "linked-project"), "120000 blob ") {
			c.t.Fatal("first commit did not preserve the symbolic link")
		}
	}
	var project struct{ Branch string }
	c.get("/api/projects/branch?repo="+url.QueryEscape(c.repo), &project)
	if project.Branch != repoInitBranch || c.git("branch", "--show-current") != repoInitBranch || c.git("remote") != "" ||
		c.git("rev-list", "--count", "HEAD") != "1" || c.git("ls-tree", "-r", "--name-only", "HEAD") != files+"\ntheora.gate.json" ||
		c.git("show", "HEAD:theora.gate.json") != plainGate ||
		c.git("show", "HEAD:AGENTS.md") != strings.ReplaceAll(c.contract, "\r\n", "\n") ||
		c.git("show", "HEAD:README.md") != "before" {
		c.t.Fatalf("first commit or branch is incorrect: %+v", project)
	}
}

func (c repoInitChat) checkRestore(register string) {
	t := c.t
	t.Helper()
	const next = "Edit again after the repository was made."
	c.sendMessage(c.path, next)
	receive(t, c.provider, c.events, next).reply <- testdir.CallReply("write", "path", "README.md", "content", "next turn")
	c.resultFor("ok")
	view := c.chatFinish(next)
	// The registration turn was backed up as plain files, the next one as a Git snapshot:
	// the change view reads across both kinds.
	seq := func(word string) int {
		return view.Items[slices.IndexFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == word })].Seq
	}
	checkChanges(t, c.testConsole, c.path, strconv.Itoa(seq(register)), seq(register), seq(next), "README.md +1 -1", "ignored.bin +1 -1")
	checkPatch(t, c.testConsole, c.path, strconv.Itoa(seq(register)), "README.md", "@@ -1,1 +1,1 @@\n-before\n\\ No newline at end of file\n+after registration\n\\ No newline at end of file\n")
	checkChanges(t, c.testConsole, c.path, strconv.Itoa(seq(next)), seq(next), 0, "README.md +1 -1")
	first := view.Items[slices.IndexFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Restorable })].Seq
	checkChanges(t, c.testConsole, c.path, "all", first, 0, "README.md +1 -1", "empty.txt +1 -0", "ignored.bin +1 -1")
	checkPatch(t, c.testConsole, c.path, "all", "README.md", "@@ -1,1 +1,1 @@\n-before\n\\ No newline at end of file\n+next turn\n\\ No newline at end of file\n")
	for _, turn := range []struct {
		word, content string
		files         bool
	}{{next, "after registration", false}, {register, "before", true}} {
		i := slices.IndexFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == turn.word })
		if i < 0 || !view.Items[i].Restorable || view.Items[i].FileRestore != turn.files {
			t.Fatalf("wrong restore action for %q", turn.word)
		}
		c.call("POST", fmt.Sprintf("%s/turns/%d/restore", c.path, view.Items[i].Seq), nil, 200)
		data, err := os.ReadFile(filepath.Join(c.repo, "README.md"))
		if err != nil || string(data) != turn.content || c.git("branch", "--show-current") != repoInitBranch {
			t.Fatalf("restored %q with the approved repository: %q (%v)", turn.word, data, err)
		}
	}
}

func (c repoInitChat) checkChangedContract() {
	t := c.t
	t.Helper()
	c.repo += "-contract"
	contractFile := filepath.Join(c.repo, "CLAUDE.md")
	contents := c.contract + strings.Repeat("x", 16<<10)
	testdir.Write(t, contractFile, contents)
	testdir.Write(t, filepath.Join(c.repo, "theora.gate.json"), plainGate)
	path := c.createConversationWithMode(c.repo, "Hello", "full")
	c.chatSession = &chatSession{testConsole: c.testConsole, events: c.events, path: path}
	c.chatReady(c.provider)
	const register = "Register using this project's contract."
	c.propose(register)
	ask := c.ask()
	c.checkPlain()
	testdir.Write(t, contractFile, contents+" revised")
	c.call("POST", ask, map[string]string{"decision": "allow_once"}, 200)
	c.resultFor("승인 대기 중 폴더의 프로젝트 계약이 바뀜")
	c.chatFinish(register)
	c.checkPlain()

	const ignored = "Try registering with the contract excluded."
	testdir.Write(t, filepath.Join(c.repo, ".gitignore"), "*\n")
	c.propose(ignored)
	c.call("POST", c.ask(), map[string]string{"decision": "allow_once"}, 200)
	c.resultFor("첫 커밋에 프로젝트 계약 파일이 없음 (CLAUDE.md)")
	view := c.chatFinish(ignored)
	if len(view.Tasks) != 0 || c.git("ls-tree", "--name-only", "HEAD") != "" {
		t.Fatalf("an ignored contract should leave the empty first commit and no Task: %+v", view.Tasks)
	}
}
