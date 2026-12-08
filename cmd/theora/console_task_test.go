package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type consoleJob struct {
	t                       *testing.T
	home, profile, repo, id string
	plan, work              []codex.Item
	onPlan                  func(context.Context) error
}

func consoleAddJob(t *testing.T, home, profile, repo string) *consoleJob {
	t.Helper()
	spec := taskloop.Task{Repo: repo, Base: "main", Outcome: "Publish the edition note", Criteria: []gate.Criterion{{Text: "The note is ready", Verify: "review"}}}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(testdir.New(t), "edition.json")
	testdir.Write(t, path, string(data))
	return &consoleJob{t: t, home: home, profile: profile, repo: repo, id: addTaskCLI(t, home, profile, path)}
}

func consoleNewJob(t *testing.T) *consoleJob {
	t.Helper()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	return consoleAddJob(t, home, profile, chatRepo(t))
}

func (j *consoleJob) answer(r *http.Request, req codex.Request) (codex.Response, error) {
	for _, tool := range req.Tools {
		switch tool.Name {
		case "spawn":
			if j.onPlan != nil {
				if err := j.onPlan(r.Context()); err != nil {
					return codex.Response{}, err
				}
			}
			items := append(slices.Clone(j.plan),
				testdir.TaskCall("spawn", "description", "Write the edition note"),
				testdir.TaskCall("wait"),
				testdir.TaskCall("propose_done", "reason", "edition ready"))
			return testdir.TaskReply(items...), nil
		case "write":
			items := append(slices.Clone(j.work),
				testdir.TaskCall("write", "path", "edition.txt", "content", "First edition\n"),
				testdir.TaskCall("report", "status", "done", "summary", "edition ready"))
			return testdir.TaskReply(items...), nil
		}
	}
	return testdir.TaskReply(testdir.TaskCall("report", "findings", []any{})), nil
}

func (j *consoleJob) runner() func(context.Context) error {
	j.t.Helper()
	db, err := store.Open(j.home)
	if err != nil {
		j.t.Fatal(err)
	}
	j.t.Cleanup(func() {
		if err := db.Close(); err != nil {
			j.t.Error(err)
		}
	})
	var log bytes.Buffer
	opts := taskloop.Options{Home: j.home, Profile: j.profile, Store: db, Client: testdir.Model(j.t, j.answer), WorkerExe: binaryPath("theora-worker"), Progress: &log,
		StartWorker: func(ctx context.Context, exe, dir string, _ sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
			return sandbox.StartHost(ctx, exe, dir, env.State)
		}}
	return func(ctx context.Context) error {
		if err := taskloop.Run(ctx, j.id, opts); err != nil {
			return fmt.Errorf("%w\n%s", err, &log)
		}
		return nil
	}
}

func (j *consoleJob) finish() {
	j.t.Helper()
	if err := j.runner()(j.t.Context()); err != nil {
		j.t.Fatal(err)
	}
}

func (j *consoleJob) session(c *testConsole, role string) string {
	j.t.Helper()
	var d struct {
		Sessions []struct {
			ID   int
			Role string
		}
	}
	c.get("/api/tasks/"+j.id, &d)
	for _, s := range d.Sessions {
		if s.Role == role {
			return fmt.Sprintf("/api/tasks/%s/sessions/%d", j.id, s.ID)
		}
	}
	j.t.Fatalf("no %s session for %s", role, j.id)
	return ""
}

// Behavior 68: the Task list shows which registered Tasks are waiting, running or finished.
func TestConsoleTaskListStates(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	waiting := consoleAddJob(t, j.home, j.profile, j.repo)
	c := startConsole(t, j.home, j.profile, "")
	check := func(id, state string) {
		t.Helper()
		var tasks []store.TaskSummary
		c.get("/api/tasks", &tasks)
		for _, task := range tasks {
			if task.ID == id && task.Display == state {
				return
			}
		}
		t.Fatalf("expected %s to be %s in task list: %+v", id, state, tasks)
	}
	started, release := make(chan struct{}), make(chan struct{})
	markStarted := sync.OnceFunc(func() { close(started) })
	j.onPlan = func(ctx context.Context) error {
		markStarted()
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	run := j.runner()
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	result := make(chan error, 1)
	wg.Go(func() { result <- run(ctx) })
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("Task ended before planning: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("Task did not begin planning")
	}
	check(j.id, "running")
	check(waiting.id, "waiting")
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	check(j.id, "stopped")
}

// Behavior 69: the session transcript shows how the selected shell command ended.
func TestConsoleShellResult(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	const command = "echo edition-verified"
	j.work = []codex.Item{testdir.TaskCall("shell", "command", command)}
	j.finish()
	c := startConsole(t, j.home, j.profile, "")
	var view session.Transcript
	c.get(j.session(c, "implementer")+"/transcript", &view)
	for _, cmd := range view.Commands {
		if cmd.Command == command && cmd.Exit != nil && *cmd.Exit == 0 && slices.Contains(cmd.Tail, "edition-verified") {
			return
		}
	}
	t.Fatalf("missing completed command: %+v", view.Commands)
}

// Behavior 70: selecting a session context entry reveals its original text.
func TestConsoleContextOriginal(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	const note = "Edition note\nPreserve the author's spelling."
	j.work = []codex.Item{{Kind: "message", Role: "assistant", Text: note}}
	j.finish()
	c := startConsole(t, j.home, j.profile, "")
	path := j.session(c, "implementer")
	var view session.Transcript
	c.get(path+"/transcript", &view)
	for _, item := range view.Tail {
		if item.Summary != "Edition note" {
			continue
		}
		var raw struct{ Item codex.Item }
		c.get(fmt.Sprintf("%s/entries/%d", path, item.ID), &raw)
		if raw.Item.Text != note {
			t.Fatalf("original note: %q", raw.Item.Text)
		}
		return
	}
	t.Fatalf("edition note missing from context: %+v", view.Tail)
}

// Behavior 71: a selected file shows its patch and an oversized patch shows a readable prefix marked as truncated.
func TestConsoleFilePatch(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	large := "Edition appendix\n" + strings.Repeat("A line in the appendix.\n", 14000) + "End of appendix\n"
	j.work = []codex.Item{testdir.TaskCall("write", "path", "appendix.txt", "content", large)}
	j.finish()
	c := startConsole(t, j.home, j.profile, "")
	patch := func(file string) (string, bool) {
		var view struct {
			Patch     string
			Truncated bool
		}
		c.get("/api/tasks/"+j.id+"/diff?file="+file, &view)
		return view.Patch, view.Truncated
	}
	if p, cut := patch("edition.txt"); cut || !strings.Contains(p, "+First edition") || strings.Contains(p, "+Edition appendix") {
		t.Fatalf("edition patch: %.400s, truncated=%v", p, cut)
	}
	if p, cut := patch("appendix.txt"); !cut || !strings.Contains(p, "+Edition appendix") || strings.Contains(p, "+End of appendix") {
		t.Fatalf("appendix patch: %.400s, truncated=%v", p, cut)
	}
}

// Behavior 72: the detail of a finished Task explains why it ended.
func TestConsoleTaskEndReason(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	j.finish()
	c := startConsole(t, j.home, j.profile, "")
	var detail struct{ Summary store.TaskSummary }
	c.get("/api/tasks/"+j.id, &detail)
	if detail.Summary.Reason != "passed" {
		t.Fatalf("ended Task reason: %q", detail.Summary.Reason)
	}
}
