package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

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

func caseTaskStopStages(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"implement", "gate", "review", "merge"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			entered := stopStage(t, f, stage)
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			first := f.runs("t1")
			j := f.e.active[taskKey{"g1", "t1"}]
			path, branch := f.e.taskTree(j.task, 1)
			f.write(filepath.Join(".theora", "tmp", "run-999-gate", "keep"), "other task")
			f.write(filepath.Join(".theora", "outputs", "g1--t1--a1", "keep"), "output")
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			awaitAttempt(f, j)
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

func casePriorityPause(t *testing.T) {
	t.Parallel()
	t.Run("same attempt after priority completes", testPriorityPauseLifecycle)
	t.Run("partially joined overlapping workers", testPriorityPausePartialJoin)
	t.Run("stale decisions do not cancel", testPriorityPauseStale)
}

func testPriorityPauseLifecycle(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	addExecutionGoal(t, f, "high", controlTasks("high"), nil)
	entered := stopStage(t, f, "implement")
	high, release := holdControlTask(f, "high")
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	path, branch := f.e.taskTree(j.task, 1)
	f.write(filepath.Join(".theora", "tmp", "run-999-gate", "keep"), "other task")
	f.write(filepath.Join(".theora", "outputs", "g1--t1--a1", "keep"), "output")
	before, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	if err != nil {
		t.Fatal(err)
	}
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	f.tick()
	awaitAttempt(f, j)
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	assertStoppedAssets(t, f, path, branch)
	after, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	if err != nil || !after.Selected || after.Generation != before.Generation {
		t.Fatal("priority pause changed execution selection", before, after, err)
	}
	closed := f.runs("t1")
	if runs := runsAt(closed, "implement"); len(runs) != 1 || runs[0].Status != "interrupted" || runs[0].Usage.Input == 0 {
		t.Fatal("priority pause lost interrupted usage/history", runs)
	}
	requireText(t, f.log.String(), `"level":"INFO"`, `"msg":"priority pause"`, `"task":"g1/t1"`, "high")
	f.tick()
	if f.e.active[taskKey{"g1", "t1"}] != nil || f.task("t1").Status != graph.Paused {
		t.Fatal("low worker restarted while priority worker occupied its slot")
	}
	j = f.e.active[taskKey{"high", "high"}]
	release <- struct{}{}
	awaitAttempt(f, j)
	f.done()
	assertPriorityContinuation(t, f, path, closed)
}

func assertPriorityContinuation(t *testing.T, f *fixture, path string, closed []store.Run) {
	if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 || len(runsAt(f.runs("t1"), "implement")) != 2 {
		t.Fatal("priority pause did not continue original attempt", f.runs("t1"))
	}
	for i, run := range f.runs("t1") {
		if i < len(closed) && run != closed[i] {
			t.Fatal("continuation rewrote usage/history", run)
		}
		if run.Attempt != 1 || run.Worktree != path {
			t.Fatal("continuation replaced worktree/attempt", run)
		}
	}
}

func testPriorityPausePartialJoin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1", "t2"), nil)
	addExecutionGoal(t, f, "high", []graph.Task{{ID: "high", Touches: []string{"t1.txt", "t2.txt"}}}, nil)
	entered1, canceled1, release1 := holdPriorityJoin(t, f, "t1")
	entered2, canceled2, release2 := holdPriorityJoin(t, f, "t2")
	high, _ := holdControlTask(f, "high")
	activateExecution(t, f)
	selectExecution(t, f, "goal", "start", "g1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered1)
	awaitSignal(t, f.waitCtx, entered2)
	j1, j2 := f.e.active[taskKey{"g1", "t1"}], f.e.active[taskKey{"g1", "t2"}]
	selectExecution(t, f, "goal", "start", "high")
	setSchedulingPriority(t, f, []string{"high"})
	f.tick()
	awaitSignal(t, f.waitCtx, canceled1)
	awaitSignal(t, f.waitCtx, canceled2)
	if f.e.active[taskKey{"high", "high"}] != nil || len(f.e.active) != 2 {
		t.Fatal("priority launched before either worker joined")
	}
	release1 <- struct{}{}
	awaitAttempt(f, j1)
	f.tick()
	f.tick()
	if f.task("t1").Status != graph.Paused || f.e.active[taskKey{"g1", "t1"}] != nil || f.provider.count("t1/implementer") != 2 {
		t.Fatal("first joined task took the held priority candidate's touches/slot")
	}
	if f.e.active[taskKey{"g1", "t2"}] != j2 || f.e.active[taskKey{"high", "high"}] != nil {
		t.Fatal("partial join released second worker's occupancy")
	}
	release2 <- struct{}{}
	awaitAttempt(f, j2)
	f.tick()
	awaitSignal(t, f.waitCtx, high)
	if len(f.e.active) != 1 || f.task("t1").Status != graph.Paused || f.task("t2").Status != graph.Paused {
		t.Fatal("low worker restarted ahead of priority after both joins")
	}
	for _, id := range []string{"t1", "t2"} {
		state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: id})
		if err != nil || !state.Selected {
			t.Fatal("priority stop cleared selection", id, state, err)
		}
	}
}

func holdPriorityJoin(t *testing.T, f *fixture, id string) (<-chan struct{}, <-chan struct{}, chan<- struct{}) {
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	t.Cleanup(func() { close(release) })
	f.provider.set(id+"/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]string{"path": id + ".txt", "content": "keep edits"})), nil
		}
		if n == 1 {
			close(entered)
			<-ctx.Done()
			close(canceled)
			awaitSignal(t, f.waitCtx, release)
			return codex.Response{}, ctx.Err()
		}
		return writeSubmit(id+".txt", "continued"), nil
	})
	return entered, canceled, release
}

func testPriorityPauseStale(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"deselect", "reorder", "remove", "close candidate", "close priority goal", "finish priority goal"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			addExecutionGoal(t, f, "before", controlTasks("prep"), nil)
			addExecutionGoal(t, f, "high", controlTasks("target"), []graph.Edge{{FromGoal: "before", From: "prep", To: "target"}})
			entered := make(chan context.Context, 1)
			f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				entered <- ctx
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			})
			activateExecution(t, f)
			selectExecution(t, f, "goal", "start", "g1")
			f.e.deps.Limits.MaxParallelTasks = 1
			f.tick()
			workerCtx := awaitSignal(t, f.waitCtx, entered)
			j := f.e.active[taskKey{"g1", "t1"}]
			selectExecution(t, f, "goal", "start", "high")
			setSchedulingPriority(t, f, []string{"high"})
			calls := 0
			f.e.beforePriorityPause = func() {
				calls++
				changePriorityDecision(t, f, change)
			}
			f.tick()
			j.mu.Lock()
			stopping := j.userStop
			j.mu.Unlock()
			if calls != 1 || stopping || f.e.active[taskKey{"g1", "t1"}] != j || f.task("t1").Status != graph.Running {
				t.Fatal("stale decision interrupted the running worker", calls, stopping, f.task("t1"))
			}
			if len(f.e.active) != 1 || workerCtx.Err() != nil {
				t.Fatal("stale decision canceled or replaced the live provider request", workerCtx.Err())
			}
		})
	}
}

func changePriorityDecision(t *testing.T, f *fixture, change string) {
	before, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	switch change {
	case "deselect":
		selectExecution(t, f, "task", "stop", "before/prep")
	case "reorder":
		setSchedulingPriority(t, f, []string{"g1", "high"})
	case "remove":
		setSchedulingPriority(t, f, nil)
	case "close candidate", "close priority goal":
		goal := "high"
		if change == "close candidate" {
			goal = "before"
		}
		if _, err := f.db.CloseGoal(f.ctx, goal, "changed during admission", "human"); err != nil {
			t.Fatal(err)
		}
	case "finish priority goal":
		finishPriorityTasks(t, f)
	}
	after, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged := before.Generation == after.Generation; unchanged != (change == "close candidate") {
		t.Fatal("stale fixture did not exercise expected generation boundary", change, before, after)
	}
}

func finishPriorityTasks(t *testing.T, f *fixture) {
	for _, r := range []graph.TaskRef{{GoalID: "before", ID: "prep"}, {GoalID: "high", ID: "target"}} {
		task, err := f.db.Task(f.ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		events := []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: f.base}}
		if task.Status == graph.Pending {
			events = append([]graph.Event{{Kind: graph.DependenciesDone, AllDependenciesDone: true}}, events...)
		}
		for _, event := range events {
			task, err = f.db.Task(f.ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.e.transition(f.ctx, task, event); err != nil {
				t.Fatal(err)
			}
		}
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

func caseTaskStopLatestStart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t1.txt"}}}, nil)
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	t.Cleanup(func() { close(release) })
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			<-ctx.Done()
			close(canceled)
			awaitSignal(t, f.waitCtx, release)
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
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	selectExecution(t, f, "task", "stop", "g1/t1")
	f.tick()
	awaitSignal(t, f.waitCtx, canceled)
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

func caseTaskStopBeforePrepare(t *testing.T) {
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
					awaitSignal(t, f.waitCtx, release)
				default:
				}
			}
			activateExecution(t, f)
			selectExecution(t, f, "task", "start", "g1/t1")
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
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

func caseTaskStopPublishedMerge(t *testing.T) {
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
			awaitSignal(t, f.waitCtx, g.entered)
			j := f.e.active[taskKey{"g1", "t1"}]
			merge := runsAt(f.runs("t1"), "merge")[0]
			appendRestartEvent(t, f, merge.ID, "note", map[string]any{"merge_validated": map[string]any{
				"head": merge.BaseCommit, "commit": merge.CandidateCommit, "code": merge.CandidateCommit,
				"pull": map[string]string{"repo": "github.com/test/repo", "base": "main", "branch": "theora/g1/t1/a1"},
			}}, f.clock.Now())
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			awaitAttempt(f, j)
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

type taskStopGate struct {
	entered chan struct{}
	mu      sync.Mutex
	calls   int
}

type taskStopGit struct {
	Git
	entered          chan struct{}
	publish, unknown bool
	mu               sync.Mutex
	calls            int
	unreadable       bool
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
