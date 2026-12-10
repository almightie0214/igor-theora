package main_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 98: a Task approved in conversation finishes independently after its console closes.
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
	model := processDetachedModel(t, started, release, progress)
	c := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Publish the note and leave the other files alone.")
	var card string
	waitConsole(t, events, "Task registration approval", func() bool {
		view := c.view(path)
		if view.Pending != nil && view.Pending.Tool == "task_add" {
			card = view.Pending.ID
			return true
		}
		return false
	})
	attach := watchRun(t, c.pid)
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
		return detail.Stage != nil && detail.Stage.Name == "검사 정의 확인"
	})
	releaseDefinition()
	waitEvent(t, started, events, "detached Task to start planning")
	releaseLanding()
	view := c.view(path)
	if len(view.Tasks) != 1 {
		t.Fatalf("expected a registered Task: %+v", view.Tasks)
	}
	replay, stopReplay := context.WithCancel(ctx)
	defer stopReplay()
	waitDefinitionChecks(t, c.events(replay, "0"), view.Tasks[0].ID)
	stopReplay()
	exited := attach()
	if exited == nil {
		t.Fatal("no run process belonging to the console")
	}
	cancel()
	c.kill() // This Task must finish after its console dies.
	finishModel()
	waitEvent(t, exited, progress, "detached Task to exit")
	// A killed console leaves its conversation sandbox for the next startup.
	startConsole(t, home, profile, "")
	data, err := os.ReadFile(filepath.Join(repo, "note.txt"))
	if err != nil || string(data) != "Finished after closing the console." {
		t.Fatalf("detached result: %q: %v", data, err)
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
	if out := runAgain(); strings.Contains(out, "검사 정의 확인") {
		t.Fatalf("repeated the same definition:\n%s", out)
	}
	setGate(strings.Replace(definition, "prepared-base", "prepared-new", 1))
	out := strings.ReplaceAll(runAgain(), "\r\n", "\n")
	for _, line := range []string{"검사 정의 확인 echo prepared-new", "검사 정의 확인 git show HEAD:CLAUDE.md", "검사 정의 확인 git rev-list --count HEAD", " 착륙\n"} {
		if strings.Count(out, line) != 1 {
			t.Errorf("expected one %q stage:\n%s", line, out)
		}
	}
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

func waitDefinitionChecks(t *testing.T, events <-chan consoleEvent, task string) {
	t.Helper()
	var checks []string
	for {
		event := receive(t, events, nil, "Task definition before its first model request")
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

func processDetachedModel(t *testing.T, started chan<- struct{}, release <-chan struct{}, progress chan<- struct{}) string {
	t.Helper()
	call, reply := testdir.Call, testdir.Reply
	model := testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Turns(reply(call("task_add", "title", "Edition note", "base", "main", "outcome", "Publish the note", "criteria", []map[string]string{{"text": "The note is ready", "verify": "review"}}, "out_of_scope", []string{"Other files"})), testdir.Text("The task was registered.")),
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
