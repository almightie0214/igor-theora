package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type taskStopGate struct {
	entered chan struct{}
	mu      sync.Mutex
	calls   int
}

func (g *taskStopGate) Run(ctx context.Context, _ string, _ [][]string, _ gate.Options) (gate.Report, error) {
	g.mu.Lock()
	g.calls++
	n := g.calls
	g.mu.Unlock()
	if n == 1 {
		close(g.entered)
		<-ctx.Done()
		return gate.Report{}, ctx.Err()
	}
	return gate.Report{Passed: true}, nil
}

type taskStopGit struct {
	Git
	entered          chan struct{}
	publish, unknown bool
	mu               sync.Mutex
	calls            int
	unreadable       bool
}

func (g *taskStopGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	g.mu.Lock()
	g.calls++
	n := g.calls
	g.mu.Unlock()
	if n != 1 {
		return g.Git.PushCommit(ctx, remote, commit, branch)
	}
	if g.publish {
		if err := g.Git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
	}
	g.mu.Lock()
	g.unreadable = g.unknown
	g.mu.Unlock()
	close(g.entered)
	<-ctx.Done()
	return ctx.Err()
}

func (g *taskStopGit) Fetch(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
	g.mu.Lock()
	fail := g.unreadable
	g.mu.Unlock()
	if fail {
		return gitops.CommandResult{}, errors.New("publication lookup unavailable")
	}
	return g.Git.Fetch(ctx, remote, branch)
}

func stopStage(t *testing.T, f *fixture, stage string) <-chan struct{} {
	entered := make(chan struct{})
	f.setGate([]string{"go", "test"})
	f.e.deps.Gate = runTempGate{run: func(gate.Options) (gate.Report, error) {
		return gate.Report{Passed: true}, nil
	}}
	switch stage {
	case "implement":
		f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "keep edits"})), nil
			}
			if n == 1 {
				close(entered)
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			if len(req.Items) < 2 || !strings.Contains(req.Items[len(req.Items)-1].Text, "# Restart") {
				t.Error("implement did not consume restored conversation")
			}
			return response(toolCall("submit", map[string]any{"summary": "Continue", "tests_run": []string{"gate"}})), nil
		})
	case "gate":
		f.e.deps.Gate = &taskStopGate{entered: entered}
	case "review":
		f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return response(codex.Item{Kind: "message", Role: "assistant", Text: "Inspecting candidate"}), nil
			}
			if n == 1 {
				close(entered)
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			if len(req.Items) < 2 || !strings.Contains(req.Items[len(req.Items)-1].Text, "# Restart") {
				t.Error("review did not consume restored conversation")
			}
			return passReview(), nil
		})
	case "merge":
		f.e.deps.Git = &taskStopGit{Git: f.git, entered: entered}
	default:
		t.Fatal("unknown stage", stage)
	}
	return entered
}

func TestTaskStopStages(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"implement", "gate", "review", "merge"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			entered := stopStage(t, f, stage)
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitSignal(t, entered)
			first := f.runs("t1")
			j := f.e.active[taskKey{"g1", "t1"}]
			path, branch := f.e.taskTree(j.task, 1)
			f.write(filepath.Join(".theora", "tmp", "run-999-gate", "keep"), "other task")
			f.write(filepath.Join(".theora", "outputs", "g1--t1--a1", "keep"), "output")
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			awaitAttempt(t, j)
			f.until(func() bool { return f.task("t1").Status == graph.Paused })
			assertStoppedAssets(t, f, path, branch)
			closed := f.runs("t1")
			before := len(f.runs("t1"))
			f.tick()
			if len(f.runs("t1")) != before {
				t.Fatal("unselected task restarted")
			}
			selectExecution(t, f, "task", "start", "g1/t1")
			f.done()
			if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
				t.Fatal("stop consumed attempt or prepared again", f.runs("t1"))
			}
			if len(f.runs("t1")) <= len(first) || len(runsAt(f.runs("t1"), stage)) != 2 {
				t.Fatal("stage did not reenter", f.runs("t1"))
			}
			for i, run := range f.runs("t1") {
				if i < len(closed) && run != closed[i] {
					t.Fatal("continuation changed existing usage/history", run)
				}
				if run.Attempt != 1 || run.Worktree != path {
					t.Fatal("attempt/worktree changed", run)
				}
			}
		})
	}
}

func assertStoppedAssets(t *testing.T, f *fixture, path, branch string) {
	if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.Paused {
		t.Fatal("not paused in same attempt", task)
	}
	for _, file := range []string{filepath.Join(path, "t1.txt"), path + ".owner", f.e.attemptOutputs(f.task("t1"), 1) + "/keep", filepath.Join(f.dir, ".theora", "tmp", "run-999-gate", "keep")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatal("lost task or unrelated assets", file, err)
		}
	}
	if exists, err := f.git.BranchExists(f.ctx, branch); err != nil || !exists {
		t.Fatal("branch lost", exists, err)
	}
	open, err := f.db.OpenRuns(f.ctx, ref(f.task("t1")))
	if err != nil || len(open) != 0 {
		t.Fatal("runs not closed", open, err)
	}
	for _, run := range f.runs("t1") {
		for _, role := range []string{"gate", "implementer", "reviewer"} {
			if _, err := os.Stat(f.e.runTemp(run.ID, role)); !os.IsNotExist(err) {
				t.Fatal("run temp remains", run.ID, role, err)
			}
		}
	}
}

func TestTaskStopLatestStart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t1.txt"}}}, nil)
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	t.Cleanup(func() { close(release) })
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			<-ctx.Done()
			close(canceled)
			<-release
			return writeSubmit("t1.txt", "late answer"), nil
		}
		if !strings.Contains(req.Items[len(req.Items)-1].Text, "Restart") {
			t.Error("continued request missing restart context")
		}
		return writeSubmit("t1.txt", "new answer"), nil
	})
	activateExecution(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	awaitSignal(t, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	selectExecution(t, f, "task", "stop", "g1/t1")
	f.tick()
	awaitSignal(t, canceled)
	selectExecution(t, f, "task", "start", "g1/t1")
	selectExecution(t, f, "task", "start", "g1/t2")
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.e.active[taskKey{"g1", "t1"}] != j || f.e.active[taskKey{"g1", "t2"}] != nil || f.provider.count("t1/implementer") != 1 || f.task("t1").Status != graph.Running {
		t.Fatal("released occupancy or launched overlapping worker")
	}
	release <- struct{}{}
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	after, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	if err != nil || !after.Selected || after.Generation != state.Generation {
		t.Fatal("late result overwrote new start", after, err)
	}
	if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("did not continue same attempt")
	}
}

func TestTaskStopContractZero(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	entered, _ := holdControlTask(f, "t1")
	f.tick()
	awaitSignal(t, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	f.tick()
	if j.userStop || f.e.active[taskKey{"g1", "t1"}] != j || f.task("t1").Status != graph.Running {
		t.Fatal("contract zero interpreted empty execution selection as a stop")
	}
}

func TestTaskStopOnlySelectedJob(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1", "t2"), nil)
	first, _ := holdControlTask(f, "t1")
	second, _ := holdControlTask(f, "t2")
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.tick()
	awaitSignal(t, first)
	awaitSignal(t, second)
	peer := f.e.active[taskKey{"g1", "t2"}]
	selectExecution(t, f, "task", "stop", "g1/t1")
	f.until(func() bool { return f.task("t1").Status == graph.Paused })
	if peer.userStop || f.e.active[taskKey{"g1", "t2"}] != peer || f.task("t2").Status != graph.Running {
		t.Fatal("individual stop canceled another task")
	}
}

func TestTaskStopJoinedContinuation(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	entered, _ := holdControlTask(f, "t1")
	f.tick()
	awaitSignal(t, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	j.cancel()
	awaitAttempt(t, j)
	// Model the same joined worker held for process replacement, not a user stop.
	<-j.done
	delete(f.e.active, taskKey{"g1", "t1"})
	a, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil {
		t.Fatal(err)
	}
	f.e.continued[taskKey{"g1", "t1"}] = a
	activateExecution(t, f)
	selectExecution(t, f, "task", "stop", "g1/t1")
	f.tick()
	if f.task("t1").Status != graph.Paused || f.task("t1").Attempt != 1 {
		t.Fatal("joined continuation ignored user stop", f.task("t1"))
	}
}

func TestTaskStopCleanupFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	entered, _ := holdControlTask(f, "t1")
	activateExecution(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	f.tick()
	awaitSignal(t, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	selectExecution(t, f, "task", "stop", "g1/t1")
	f.e.mu.Lock()
	err := f.e.stopTasks(f.ctx)
	f.e.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	awaitAttempt(t, j)
	tmp := filepath.Join(f.dir, ".theora", "tmp")
	if err := os.RemoveAll(tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Tick(f.ctx); err == nil || !strings.Contains(err.Error(), "task stop cleanup") {
		t.Fatal("cleanup error not surfaced", err)
	}
	if f.task("t1").Status != graph.Running || f.e.active[taskKey{"g1", "t1"}] != j {
		t.Fatal("cleanup failure freed task occupancy")
	}
	if err := os.Remove(tmp); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if f.task("t1").Status != graph.Paused {
		t.Fatal("cleanup repair did not finish stop")
	}
}

func TestTaskStopBeforePrepare(t *testing.T) {
	t.Parallel()
	for _, timing := range []string{"after stop", "during stop"} {
		t.Run(timing, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			entered, release := make(chan struct{}), make(chan struct{}, 1)
			t.Cleanup(func() { close(release) })
			first := make(chan struct{}, 1)
			first <- struct{}{}
			f.e.beforeAttempt = func() {
				select {
				case <-first:
					close(entered)
					<-release
				default:
				}
			}
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitSignal(t, entered)
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			if len(f.runs("t1")) != 0 || f.task("t1").Status != graph.Running {
				t.Fatal("fixture did not stop before first run")
			}
			if timing == "during stop" {
				selectExecution(t, f, "task", "start", "g1/t1")
				f.tick()
				if len(f.runs("t1")) != 0 {
					t.Fatal("duplicate job before join")
				}
			}
			release <- struct{}{}
			if timing == "after stop" {
				f.until(func() bool { return f.task("t1").Status == graph.Paused })
				if len(f.runs("t1")) != 0 {
					t.Fatal("stop fabricated a run")
				}
				selectExecution(t, f, "task", "start", "g1/t1")
			}
			f.done()
			if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
				t.Fatal("restart did not prepare the same attempt", f.task("t1"), f.runs("t1"))
			}
		})
	}
}

func TestTaskStopRestartPublication(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"after result", "before result"} {
		t.Run(cut, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitAttempt(t, f.e.active[taskKey{"g1", "t1"}])
			run := runsAt(f.runs("t1"), "merge")[0]
			var published mergeResult
			if err := json.Unmarshal([]byte(run.Result), &published); err != nil {
				t.Fatal(err)
			}
			if run.Status != "succeeded" || published.New == "" || f.task("t1").Status != graph.Running {
				t.Fatal("fixture missed the pre-transition cut", run, f.task("t1"))
			}
			if cut == "before result" {
				// Process death discards the in-memory result, not merge_validated events.
				executionSQL(t, f, "UPDATE runs SET status='running',failure='',result='',finished_at=NULL WHERE id=?", run.ID)
			}
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.e = New(f.deps)
			f.tick()
			if f.task("t1").Status != graph.Done || f.task("t1").MergedCommit != published.New {
				t.Fatal("restart forgot publication", f.task("t1"))
			}
			if len(f.calls("PushCommit")) != 1 {
				t.Fatal("restart republished")
			}
			last := runsAt(f.runs("t1"), "merge")
			if last[len(last)-1].Status != "succeeded" {
				t.Fatal("done lacks durable merge success", last)
			}
		})
	}
}

type taskStopCheckGit struct {
	Git
	check func(context.Context) error
}

func (g taskStopCheckGit) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	if err := g.check(ctx); err != nil {
		return false, err
	}
	return g.Git.IsAncestor(ctx, a, b)
}

func TestTaskStopPublicationCheckFailure(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"git", "finish"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			g := &taskStopGit{Git: f.git, entered: make(chan struct{}), publish: true, unknown: true}
			f.e.deps.Git = g
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitSignal(t, g.entered)
			j := f.e.active[taskKey{"g1", "t1"}]
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			awaitAttempt(t, j)
			g.mu.Lock()
			g.unreadable = false
			g.mu.Unlock()
			if fault == "git" {
				f.e.deps.Git = taskStopCheckGit{Git: g, check: func(ctx context.Context) error {
					runs, err := f.db.OpenRuns(ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
					if err != nil {
						return err
					}
					if len(runs) > 0 {
						return errors.New("check fault")
					}
					return nil
				}}
			} else {
				executionSQL(t, f, `CREATE TRIGGER stop_finish_fault BEFORE UPDATE OF status ON runs
				WHEN NEW.stage='merge' AND NEW.status='succeeded' BEGIN SELECT RAISE(ABORT,'check fault'); END`)
			}
			err := f.e.Tick(f.ctx)
			if err == nil || !strings.Contains(err.Error(), "check fault") {
				t.Fatal("fault missed confirmation run", err)
			}
			assertStoppedCheckClosed(t, f, j)
			if fault == "finish" {
				executionSQL(t, f, "DROP TRIGGER stop_finish_fault")
			}
			f.e.deps.Git = g
			f.until(func() bool { return f.task("t1").Status == graph.Done })
			if len(f.calls("PushCommit")) != 1 {
				t.Fatal("confirmation republished")
			}
		})
	}
}

func assertStoppedCheckClosed(t *testing.T, f *fixture, j *job) {
	if f.task("t1").Status != graph.Running || f.e.active[taskKey{"g1", "t1"}] != j {
		t.Fatal("failed confirmation freed occupancy")
	}
	open, err := f.db.OpenRuns(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || len(open) != 0 {
		t.Fatal("confirmation left an open run", open, err)
	}
	merges := runsAt(f.runs("t1"), "merge")
	last := merges[len(merges)-1]
	if len(merges) != 2 || last.Status != "interrupted" || !strings.Contains(last.Result, `"publication_unknown":true`) {
		t.Fatal("failed confirmation lost its uncertainty", merges)
	}
}

func TestTaskStopPublishedMerge(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"confirmed", "unknown published", "unknown absent"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			g := &taskStopGit{Git: f.git, entered: make(chan struct{}), publish: mode != "unknown absent", unknown: mode != "confirmed"}
			f.e.deps.Git = g
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitSignal(t, g.entered)
			j := f.e.active[taskKey{"g1", "t1"}]
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			awaitAttempt(t, j)
			if g.unknown {
				err := f.e.Tick(f.ctx)
				if err == nil || !strings.Contains(err.Error(), "publication lookup unavailable") || f.task("t1").Status != graph.Running || f.e.active[taskKey{"g1", "t1"}] != j {
					t.Fatal("unknown publication reported paused or lost occupancy", err, f.task("t1"))
				}
				g.mu.Lock()
				g.unreadable = false
				g.mu.Unlock()
			}
			want := graph.Done
			if !g.publish {
				want = graph.Paused
			}
			f.until(func() bool { return f.task("t1").Status == want })
			if g.publish {
				merges := runsAt(f.runs("t1"), "merge")
				if merges[len(merges)-1].Status != "succeeded" || f.task("t1").MergedCommit == "" {
					t.Fatal("done lacks durable publication", merges)
				}
			}
			g.mu.Lock()
			calls := g.calls
			g.mu.Unlock()
			if calls != 1 {
				t.Fatal("stop published again", calls)
			}
		})
	}
}
