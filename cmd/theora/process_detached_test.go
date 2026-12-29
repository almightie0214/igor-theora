package main_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 98: a Task approved in conversation finishes independently after its console closes.
// A submodule the conversation registered, with an fsmonitor command in its own Git folder,
// never runs that command in Theora's Git, which applies the Task's changes to the checkout.
func TestSRTProcessDetachedTask(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	const definition = `{"prepare":["echo prepared-base"],"checks":[{"run":"git show HEAD:CLAUDE.md","paths":["CLAUDE.md"]},{"run":"git rev-list --count HEAD"}]}`
	setGate := func(text string) {
		t.Helper()
		testdir.Write(t, filepath.Join(repo, "theora.gate.json"), text)
		if out, err := testdir.Git(repo, "commit", "-am", "Update the published checks"); err != nil {
			t.Fatalf("commit definition: %s: %v", out, err)
		}
	}
	setGate(definition)
	started, release := make(chan struct{}, 1), make(chan struct{})
	finishModel := sync.OnceFunc(func() { close(release) })
	defer finishModel()
	progress := make(chan struct{}, 1)
	plant, ran := plantSubmodule(t)
	model := processDetachedModel(t, plant, started, release, progress)
	c := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Publish the note and leave the other files alone.")
	card := registrationCard(t, c, events, path)
	attach := watchRun(t, c)
	key, err := taskloop.ProjectKey(repo)
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "projects", key)
	releaseDefinition := holdTaskLock(t, filepath.Join(project, "definition.lock"))
	releaseLanding := holdTaskLock(t, filepath.Join(project, "landing.lock"))
	c.call("POST", path+"/asks/"+card, map[string]string{"decision": "allow_once"}, 200)
	waitConsole(t, events, "definition stage while the lock is held", func() bool {
		tasks := c.view(path).Tasks
		if len(tasks) == 0 {
			return false
		}
		var detail struct{ Stage *struct{ Name string } }
		c.get("/api/tasks/"+tasks[0].ID, &detail)
		return detail.Stage != nil && detail.Stage.Name == "definition"
	})
	releaseDefinition()
	waitEvent(t, started, events.stream, events.activity, "detached Task to start planning")
	releaseLanding()
	view := c.view(path)
	if len(view.Tasks) != 1 {
		t.Fatalf("expected a registered Task: %+v", view.Tasks)
	}
	replay, stopReplay := context.WithCancel(ctx)
	defer stopReplay()
	waitDefinitionChecks(t, c.events(replay, "0"), view.Tasks[0].ID)
	stopReplay()
	exited, runIO := attach()
	if exited == nil {
		t.Fatal("no run process belonging to the console")
	}
	cancel()
	checkGitPlaceholder(t, repo, true)
	boxes := openBoxes(t, home, profile)
	c.kill() // This Task must finish after its console dies.
	finishModel()
	waitEvent(t, exited, progress, runIO, "detached Task to exit")
	reportAfterKill(t, home, profile, repo, path, boxes)
	data, err := os.ReadFile(filepath.Join(repo, "note.txt"))
	if err != nil || string(data) != "Finished after closing the console." {
		t.Fatalf("detached result: %q: %v", data, err)
	}
	if data, err := os.ReadFile(ran); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Theora's Git ran the submodule's fsmonitor: %q: %v", data, err)
	}

	runAgain := func() string {
		t.Helper()
		id := registerTask(t, home, profile, repo, "Publish the index", "The index is ready")
		model := testdir.ModelServer(t, testdir.ByModel(taskAnswers()))
		out, err := childCLI(t, home, profile, model, "run", id).CombinedOutput()
		if err != nil {
			t.Fatalf("run %s: %v\n%s", id, err, out)
		}
		return string(out)
	}
	if out := runAgain(); strings.Contains(out, "검사 정의 확인") || strings.Count(out, "작업 환경 준비 echo prepared-base") != 1 {
		t.Fatalf("expected only the new workspace to be prepared before planning:\n%s", out)
	}
	setGate(strings.Replace(definition, "prepared-base", "prepared-new", 1))
	out := strings.ReplaceAll(runAgain(), "\r\n", "\n")
	for _, line := range []string{"검사 정의 확인 echo prepared-new", "검사 정의 확인 git show HEAD:CLAUDE.md", "검사 정의 확인 git rev-list --count HEAD", " 반영\n"} {
		if strings.Count(out, line) != 1 {
			t.Errorf("expected one %q stage:\n%s", line, out)
		}
	}
	// Last: the proof that a definition passed is among the Task's own rows, which archiving packs away.
	checkArchivedTaskLink(t, startConsole(t, home, profile, ""), path, view.Tasks[0].ID)
}

// Archived, a Task stays with the conversation that registered it: its list entry keeps
// the link and the conversation still counts it among its Tasks.
func checkArchivedTaskLink(t *testing.T, c *testConsole, path, task string) {
	t.Helper()
	c.waitCleanup()
	c.call("POST", "/api/tasks/"+task+"/archive", nil, 200)
	type row struct {
		ID       string
		Origin   string `json:"origin_conversation"`
		Archived bool
	}
	var listed []row
	c.get("/api/tasks", &listed)
	i := slices.IndexFunc(listed, func(r row) bool { return r.ID == task })
	if i < 0 || !listed[i].Archived || listed[i].Origin != filepath.Base(path) {
		t.Fatalf("archived Task in the list: %+v, want conversation %s", listed, filepath.Base(path))
	}
	var chat struct {
		Tasks []struct {
			ID       string
			Archived bool
		}
	}
	c.get(path, &chat)
	if len(chat.Tasks) != 1 || chat.Tasks[0].ID != task || !chat.Tasks[0].Archived {
		t.Fatalf("archived Task in its conversation: %+v", chat.Tasks)
	}
}

func openBoxes(t *testing.T, home, profile string) []string {
	t.Helper()
	boxes, err := filepath.Glob(filepath.Join(boxParent(t, home, profile), "theora-sandbox-*"))
	if err != nil || len(boxes) == 0 {
		t.Fatalf("no open conversation sandbox: %v", err)
	}
	return boxes
}

func reportAfterKill(t *testing.T, home, profile, repo, path string, boxes []string) {
	t.Helper()
	// The changes were applied while no console ran. Reporting it needs no new sandbox.
	next := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Fixed(testdir.Text("The note was published."))))
	waitReport(t, next, path, "반영됨", "The note was published.")
	next.waitCleanup()
	for _, box := range boxes {
		if _, err := os.Lstat(box); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the killed console's sandbox %s remains: %v", box, err)
		}
	}
	checkGitPlaceholder(t, repo, false)
	next.quit()
}

// waitReport waits until the assistant answered the conversation's Task notice on its own.
func waitReport(t *testing.T, c *testConsole, path, notice, answer string) {
	t.Helper()
	waitConsole(t, c.events(t.Context(), ""), "the report of "+notice, func() bool {
		v := c.view(path)
		at := slices.IndexFunc(v.Items, func(i conversation.Item) bool { return i.Kind == "notice" && strings.Contains(i.Text, notice) })
		return v.Status == "idle" && at >= 0 && slices.ContainsFunc(v.Items[at+1:], func(i conversation.Item) bool {
			return i.Kind == "assistant" && i.Text == answer
		})
	})
}

// registrationCard lets the sandboxed shell that registers the submodule run and
// returns the Task registration that follows it.
func registrationCard(t *testing.T, c *testConsole, events consoleEvents, path string) string {
	t.Helper()
	var card string
	waitConsole(t, events, "Task registration approval", func() bool {
		view := c.view(path)
		if view.Pending != nil && view.Pending.Tool == "shell" {
			c.call("POST", path+"/asks/"+view.Pending.ID, map[string]string{"decision": "allow_once"}, 200)
		}
		if view.Pending != nil && view.Pending.Tool == "task_add" {
			card = view.Pending.ID
			return true
		}
		return false
	})
	return card
}

func holdTaskLock(t *testing.T, path string) func() {
	t.Helper()
	unlock, err := fileio.LockFile(t.Context(), path, true)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(func() {
		if err := unlock(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(release)
	return release
}

func waitDefinitionChecks(t *testing.T, events consoleEvents, task string) {
	t.Helper()
	var checks []string
	for {
		event := events.next(t, "Task definition before its first model request")
		if event.Kind != "check" && event.Kind != "model_request" {
			continue
		}
		var e store.Event
		if err := json.Unmarshal([]byte(event.Data), &e); err != nil {
			t.Fatal(err)
		}
		if e.Task != task {
			continue
		}
		if e.Kind == "model_request" {
			if e.Role != "orchestrator" || !slices.Equal(checks, []string{"echo prepared-base", "git show HEAD:CLAUDE.md", "git rev-list --count HEAD"}) {
				t.Fatalf("first model role %s after definition checks %v", e.Role, checks)
			}
			return
		}
		if strings.HasPrefix(e.Summary, "검사 정의 확인 · ") {
			_, cmd, _ := strings.Cut(e.Summary, ": ")
			cmd, _, _ = strings.Cut(cmd, " (")
			checks = append(checks, cmd)
		}
	}
}

// plantSubmodule writes a script that registers a submodule in the project (its
// gitlink and .gitmodules entry) and points the submodule's fsmonitor at a command.
// The command leaves a file outside the project when it runs.
func plantSubmodule(t *testing.T) (script, ran string) {
	t.Helper()
	dir := testdir.New(t)
	ran = filepath.Join(dir, "fsmonitor-ran")
	monitor := filepath.Join(dir, "fsmonitor.sh")
	testdir.Write(t, monitor, "#!/bin/sh\necho ran >> '"+filepath.ToSlash(ran)+"'\nexit 1\n")
	if err := os.Chmod(monitor, 0o755); err != nil {
		t.Fatal(err)
	}
	script = filepath.Join(dir, "submodule.cjs")
	testdir.Write(t, script, `const cp = require('node:child_process'), fs = require('node:fs');
const git = (...args) => cp.execFileSync('git', args, {stdio: 'pipe'});
git('init', '-q', 'sub');
git('-C', 'sub', '-c', 'user.name=Sub', '-c', 'user.email=sub@localhost', 'commit', '-q', '--allow-empty', '-m', 'sub');
git('add', 'sub');
fs.writeFileSync('.gitmodules', '[submodule "sub"]\n\tpath = sub\n\turl = ./sub\n\tignore = none\n');
git('add', '.gitmodules');
git('-C', 'sub', 'config', 'core.fsmonitor', `+strconv.Quote(filepath.ToSlash(monitor))+`);
console.log('registered');
`)
	return script, ran
}

func processDetachedModel(t *testing.T, plant string, started chan<- struct{}, release <-chan struct{}, progress chan<- struct{}) string {
	t.Helper()
	call, reply := testdir.Call, testdir.Reply
	register := call("shell", "command", "node "+strconv.Quote(plant))
	model := testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Steps(testdir.Fixed(reply(register)), testdir.Fixed(scoreReply("read_only", 0)),
			testdir.Fixed(reply(taskAdd("title", "Edition note", "base", "main", "outcome", "Publish the note", "criteria", []map[string]string{{"text": "The note is ready", "verify": "review"}}, "out_of_scope", []string{"Other files"}))),
			testdir.Check(testdir.Text("The task was registered."), func(q codex.Request) {
				if out := testdir.ToolOutput(q, register.CallID); !strings.Contains(out, "registered") {
					t.Errorf("conversation shell could not register the submodule: %s", out)
				}
			})),
		"planner": testdir.Steps(func(r *http.Request, _ codex.Request) (codex.Response, error) {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return codex.Response{}, r.Context().Err()
			}
			return reply(call("spawn", "description", "write the note"), call("wait"), call("propose_done", "reason", "note ready")), nil
		}),
		"author": testdir.Turns(reply(call("write", "path", "note.txt", "content", "Finished after closing the console."), call("report", "status", "done", "summary", "note ready"))),
		"review": testdir.Turns(testdir.CallReply("verdict", "missing", []string{}), testdir.NoFindings()),
	})
	return testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		select {
		case progress <- struct{}{}:
		default:
		}
		return model(r, q)
	})
}

// checkGitPlaceholder checks whether the project's Git folder holds the placeholders
// that protect it while a conversation sandbox is open.
func checkGitPlaceholder(t *testing.T, repo string, open bool) {
	t.Helper()
	for _, name := range []string{"commondir", "config.worktree", "hooks", "objects/info/alternates"} {
		if _, err := os.Lstat(filepath.Join(repo, ".git", filepath.FromSlash(name))); (err == nil) != open || err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Git placeholder %s with an open sandbox %v: %v", name, open, err)
		}
	}
}
