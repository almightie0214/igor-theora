package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

func (*taskStopGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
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
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			entered := stopStage(t, f, stage)
			clearSelection(t, f)
			selectExecution(t, f, "task", "start", "G-1/T-1")
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			first := f.runs("T-1")
			j := f.e.active[taskKey{"G-1", "T-1"}]
			path, branch := f.e.taskTree(j.task, 1)
			f.write(filepath.Join(".theora", "tmp", "run-999-gate", "keep"), "other task")
			f.write(filepath.Join(".theora", "outputs", "G-1--T-1--a1", "keep"), "output")
			selectExecution(t, f, "task", "stop", "G-1/T-1")
			f.tick()
			awaitAttempt(f, j)
			f.until(func() bool { return f.task("T-1").Status == graph.Paused })
			assertStoppedAssets(t, f, path, branch)
			closed := f.runs("T-1")
			before := len(f.runs("T-1"))
			f.tick()
			if len(f.runs("T-1")) != before {
				t.Fatal("unselected task restarted")
			}
			selectExecution(t, f, "task", "start", "G-1/T-1")
			f.done()
			if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 {
				t.Fatal("stop consumed attempt or prepared again", f.runs("T-1"))
			}
			if len(f.runs("T-1")) <= len(first) || len(runsAt(f.runs("T-1"), stage)) != 2 {
				t.Fatal("stage did not reenter", f.runs("T-1"))
			}
			for i, run := range f.runs("T-1") {
				if i < len(closed) && run != closed[i] {
					t.Fatal("continuation changed existing usage/history", run)
				}
				if run.Attempt != 1 || run.Worktree != path {
					t.Fatal("attempt/worktree changed", run)
				}
			}
		}))
	}
}

func assertStoppedAssets(t *testing.T, f *fixture, path, branch string) {
	if task := f.task("T-1"); task.Attempt != 1 || task.Status != graph.Paused {
		t.Fatal("not paused in same attempt", task)
	}
	for _, file := range []string{filepath.Join(path, "t1.txt"), path + ".owner", f.e.attemptOutputs(f.task("T-1"), 1) + "/keep", filepath.Join(f.dir, ".theora", "tmp", "run-999-gate", "keep")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatal("lost task or unrelated assets", file, err)
		}
	}
	if exists, err := f.git.BranchExists(f.ctx, branch); err != nil || !exists {
		t.Fatal("branch lost", exists, err)
	}
	open, err := f.db.OpenRuns(f.ctx, ref(f.task("T-1")))
	if err != nil || len(open) != 0 {
		t.Fatal("runs not closed", open, err)
	}
	for _, run := range f.runs("T-1") {
		for _, role := range []string{"gate", "implementer", "reviewer"} {
			if _, err := os.Stat(f.e.runTemp(run.ID, role)); !os.IsNotExist(err) {
				t.Fatal("run temp remains", run.ID, role, err)
			}
		}
	}
}

func caseTaskStopLatestStart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseTaskStopLatestStart)
}

func bubblecaseTaskStopLatestStart(t *testing.T) {

	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}, {ID: "T-2", Touches: []string{"t1.txt"}}}, nil)
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	t.Cleanup(func() { close(release) })
	f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			<-ctx.Done()
			close(canceled)
			select {
			case <-release:
			case <-f.waitCtx.Done():
				err := f.waitCtx.Err()
				t.Errorf("signal did not arrive before test deadline: %v", err)
				return codex.Response{}, err
			}
			return writeSubmit("t1.txt", "late answer"), nil
		}
		return writeSubmit("t1.txt", "new answer"), nil
	})
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, canceled)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	selectExecution(t, f, "task", "start", "G-1/T-2")
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.e.active[taskKey{"G-1", "T-1"}] != j || f.e.active[taskKey{"G-1", "T-2"}] != nil || f.provider.count("T-1/implementer") != 1 || f.task("T-1").Status != graph.Running {
		t.Fatal("released occupancy or launched overlapping worker")
	}
	release <- struct{}{}
	f.until(func() bool { return f.task("T-1").Status == graph.Done })
	after, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
	if err != nil || !after.Selected || after.Generation != state.Generation {
		t.Fatal("late result overwrote new start", after, err)
	}
	if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 {
		t.Fatal("did not continue same attempt")
	}
}

func caseTaskStopBeforePrepare(t *testing.T) {
	t.Parallel()
	for _, timing := range []string{"after stop", "during stop"} {
		t.Run(timing, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			entered, release := make(chan struct{}), make(chan struct{}, 1)
			t.Cleanup(func() { close(release) })
			first := make(chan struct{}, 1)
			first <- struct{}{}
			f.e.beforeAttempt = func() {
				select {
				case <-first:
					close(entered)
					select {
					case <-release:
					case <-f.waitCtx.Done():
						t.Errorf("signal did not arrive before test deadline: %v", f.waitCtx.Err())
					}
				default:
				}
			}
			clearSelection(t, f)
			selectExecution(t, f, "task", "start", "G-1/T-1")
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			selectExecution(t, f, "task", "stop", "G-1/T-1")
			f.tick()
			if len(f.runs("T-1")) != 0 || f.task("T-1").Status != graph.Running {
				t.Fatal("fixture did not stop before first run")
			}
			if timing == "during stop" {
				selectExecution(t, f, "task", "start", "G-1/T-1")
				f.tick()
				if len(f.runs("T-1")) != 0 {
					t.Fatal("duplicate job before join")
				}
			}
			release <- struct{}{}
			if timing == "after stop" {
				f.until(func() bool { return f.task("T-1").Status == graph.Paused })
				if len(f.runs("T-1")) != 0 {
					t.Fatal("stop fabricated a run")
				}
				selectExecution(t, f, "task", "start", "G-1/T-1")
			}
			f.done()
			if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 {
				t.Fatal("restart did not prepare the same attempt", f.task("T-1"), f.runs("T-1"))
			}
		}))
	}
}

func caseTaskStopPublishedMerge(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"confirmed", "unknown published", "unknown absent"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			g := &taskStopGit{Git: f.git, entered: make(chan struct{}), publish: mode != "unknown absent", unknown: mode != "confirmed"}
			f.e.deps.Git = g
			clearSelection(t, f)
			selectExecution(t, f, "task", "start", "G-1/T-1")
			f.tick()
			awaitSignal(t, f.waitCtx, g.entered)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			merge := runsAt(f.runs("T-1"), "merge")[0]
			appendRestartEvent(t, f, merge.ID, "note", map[string]any{"merge_validated": map[string]any{
				"head": merge.BaseCommit, "commit": merge.CandidateCommit, "code": merge.CandidateCommit,
				"pull": map[string]string{"repo": "github.com/test/repo", "base": "main", "branch": "theora/G-1/T-1/a1"},
			}}, f.clock.Now())
			selectExecution(t, f, "task", "stop", "G-1/T-1")
			f.tick()
			awaitAttempt(f, j)
			if g.unknown {
				err := f.e.Tick(f.ctx)
				if err == nil || !strings.Contains(err.Error(), "publication lookup unavailable") || f.task("T-1").Status != graph.Running || f.e.active[taskKey{"G-1", "T-1"}] != j {
					t.Fatal("unknown publication reported paused or lost occupancy", err, f.task("T-1"))
				}
				g.mu.Lock()
				g.unreadable = false
				g.mu.Unlock()
			}
			want := graph.Done
			if !g.publish {
				want = graph.Paused
			}
			f.until(func() bool { return f.task("T-1").Status == want })
			if g.publish {
				merges := runsAt(f.runs("T-1"), "merge")
				if merges[len(merges)-1].Status != "succeeded" || f.task("T-1").MergedCommit == "" {
					t.Fatal("done lacks durable publication", merges)
				}
			}
			g.mu.Lock()
			calls := g.calls
			g.mu.Unlock()
			if calls != 1 {
				t.Fatal("stop published again", calls)
			}
		}))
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
		f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "keep edits"})), nil
			}
			if n == 1 {
				close(entered)
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			return response(toolCall("submit", map[string]any{"summary": "Continue", "tests_run": []string{}})), nil
		})
	case "gate":
		f.e.deps.Gate = &taskStopGate{entered: entered}
	case "review":
		f.provider.set("T-1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return response(codex.Item{Kind: "message", Role: "assistant", Text: "Inspecting candidate"}), nil
			}
			if n == 1 {
				close(entered)
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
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

// A returned failure cannot be canceled into Interrupted: collection must honor
// the durable prerequisite obligation rather than the worker's earlier result.
func caseReturnedPrerequisiteFailure(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"implement", "review"} {
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			f.provider.set("T-1/"+map[string]string{"implement": "implementer", "review": "reviewer"}[stage], func(context.Context, codex.Request, int) (codex.Response, error) {
				return codex.Response{}, codex.ErrProviderUnavailable
			})
			f.tick()
			j := f.e.active[taskKey{"G-1", "T-1"}]
			out := awaitSignal(t, f.waitCtx, j.done)
			j.done <- out
			if out.err != nil || out.event.Kind != graph.AttemptFailed || out.event.Failure != graph.ProviderUnavailable || f.task("T-1").Status != graph.Running {
				t.Fatal("fixture did not return failure before collection", out, f.task("T-1"))
			}
			prepares := runsAt(f.runs("T-1"), "prepare")
			failed := runsAt(f.runs("T-1"), stage)
			if len(prepares) != 1 || prepares[0].Status != "succeeded" || len(failed) != 1 || failed[0].Failure != graph.ProviderUnavailable {
				t.Fatal("fixture did not retain succeeded prepare and failed stage", prepares, failed)
			}
			before, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			addPrerequisite(t, f)
			f.tick()
			assertPrerequisiteRestart(t, f, 2, graph.Pending)
			after, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			if before.Selected != after.Selected || before.Generation != after.Generation {
				t.Fatal("collection overwrote selection", before, after)
			}
			if got := runsAt(f.runs("T-1"), stage); len(got) != 1 || got[0] != failed[0] {
				t.Fatal("collection rewrote the returned failure", got)
			}
			assertPrerequisiteNoChoice(t, f)
			checkReturnedFailurePrepare(t, f)
		}))
	}
}

func checkReturnedFailurePrepare(t *testing.T, f *fixture) {
	t.Helper()
	next := f.commit(map[string]string{"wait.txt": "landed after returned failure"})
	landPrerequisite(t, f, next)
	entered, _ := holdControlTask(f, "T-1")
	f.clock.advance(f.deps.Limits.ProviderBackoffMax)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	prepares := runsAt(f.runs("T-1"), "prepare")
	if len(prepares) != 2 || prepares[1].Attempt != 2 || prepares[1].Round != 1 || resumeBase(prepares[1]) != next || prepares[1].Worktree == prepares[0].Worktree {
		t.Fatal("returned failure resumed the old attempt instead of preparing", prepares)
	}
	impl := runsAt(f.runs("T-1"), "implement")
	last := impl[len(impl)-1]
	if last.Attempt != 2 || last.Round != 1 || last.Worktree != prepares[1].Worktree {
		t.Fatal("first execution after prerequisite did not use fresh prepare", impl)
	}
}

type mergeHoldGate struct {
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
	started bool
}

func (*mergeHoldGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *mergeHoldGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) == "integration" {
		g.mu.Lock()
		first := !g.started
		if first {
			g.started = true
		}
		g.mu.Unlock()
		if first {
			close(g.entered)
			select {
			case <-g.release:
			case <-ctx.Done():
				return gate.Report{}, ctx.Err()
			}
		}
	}
	return scriptGate{}.Run(ctx, path, commands, opts)
}

func caseTaskStopMergeWait(t *testing.T) {
	t.Parallel()
	t.Run("waiting_merge_lock", parallelFixtureBubble(checkStopWaitingMergeLock))
	for _, published := range []bool{true, false} {
		name := "stop_publication_deferred_absent"
		if published {
			name = "stop_publication_deferred_published"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) { checkStopPublicationDeferred(t, published) }))
	}
	t.Run("merge_retry_validated_stop", parallelFixtureBubble(checkStopValidatedMergeLock))
	for _, restart := range []bool{false, true} {
		name := "idle_user_stop_deferred"
		if restart {
			name = "idle_restart_stop_deferred"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) { checkIdleStopPublicationDeferred(t, restart) }))
	}
}

func checkStopWaitingMergeLock(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}, {ID: "T-2", Touches: []string{"t2.txt"}}}, nil)
	mg := &mergeHoldGate{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { closeOnce(mg.release) })
	f.e.deps.Gate = mg
	f.e.deps.Limits.MaxParallelTasks = 2
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"other.txt": "moved main\n"}))
		return passReview(), nil
	})
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, mg.entered)

	selectExecution(t, f, "task", "start", "G-1/T-2")
	f.tick()
	awaitHeld(f, "T-2", "merge")
	j2 := f.e.active[taskKey{"G-1", "T-2"}]
	selectExecution(t, f, "task", "stop", "G-1/T-2")
	f.tick()
	awaitAttempt(f, j2)
	f.tick()
	if task := f.task("T-2"); task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatalf("waiting merge did not finish stopping while merge lock was held: %+v", task)
	}
	if f.task("T-1").Status != graph.Running || f.e.active[taskKey{"G-1", "T-2"}] != nil {
		t.Fatal("stopping waiter disturbed holder or left waiter active")
	}
	closeOnce(mg.release)
	f.until(func() bool { return f.task("T-1").Status == graph.Done })
	selectExecution(t, f, "task", "start", "G-1/T-2")
	f.until(func() bool { return f.task("T-2").Status == graph.Done })
}

func checkStopPublicationDeferred(t *testing.T, published bool) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}, {ID: "T-2", Touches: []string{"t2.txt"}}}, nil)
	mg := &mergeHoldGate{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { closeOnce(mg.release) })
	f.e.deps.Gate = mg
	f.e.deps.Limits.MaxParallelTasks = 2
	entered := make(chan struct{})
	var mu sync.Mutex
	pushCalls := 0
	failFetches := 0
	f.e.deps.Git = publicationGit{
		Git: f.git,
		push: func(ctx context.Context, remote, commit, branch string) error {
			mu.Lock()
			pushCalls++
			first := pushCalls == 1
			mu.Unlock()
			if !first {
				return f.git.PushCommit(ctx, remote, commit, branch)
			}
			if published {
				if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
					return err
				}
			}
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		},
		fetch: func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
			mu.Lock()
			fail := failFetches > 0
			if fail {
				failFetches--
			}
			mu.Unlock()
			if fail {
				return gitops.CommandResult{}, errors.New("publication lookup unavailable")
			}
			return f.git.Fetch(ctx, remote, branch)
		},
	}
	f.provider.set("T-2/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"other.txt": "moved main\n"}))
		return passReview(), nil
	})
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j1 := f.e.active[taskKey{"G-1", "T-1"}]

	selectExecution(t, f, "task", "start", "G-1/T-2")
	f.tick()
	awaitHeld(f, "T-2", "merge")

	mu.Lock()
	failFetches = 2
	mu.Unlock()
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.tick()
	awaitAttempt(f, j1)
	awaitSignal(t, f.waitCtx, mg.entered)

	if err := f.e.Tick(f.ctx); err != nil {
		t.Fatalf("Tick failed or blocked while merge lock was held: %v", err)
	}
	if f.task("T-1").Status != graph.Running || f.e.active[taskKey{"G-1", "T-1"}] != j1 {
		t.Fatalf("deferred stop lost running/stopping occupancy: %+v active=%v", f.task("T-1"), f.e.active[taskKey{"G-1", "T-1"}] != nil)
	}

	closeOnce(mg.release)
	want := graph.Paused
	if published {
		want = graph.Done
	}
	f.until(func() bool { return f.task("T-1").Status == want && f.task("T-2").Status == graph.Done })
	if published && f.task("T-1").MergedCommit == "" {
		t.Fatal("confirmed published stop missing merged commit")
	}
	if !published && f.task("T-1").PauseReason != graph.UserStop {
		t.Fatalf("absent publication stop pause reason = %q", f.task("T-1").PauseReason)
	}
	mu.Lock()
	calls := pushCalls
	mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected 2 pushes (t1 once, t2 once), got %d", calls)
	}
}

func checkStopValidatedMergeLock(t *testing.T) {
	f := newFixture(t, []graph.Task{
		{ID: "T-1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt", "base.txt"}},
		{ID: "T-2", Touches: []string{"t2.txt"}},
	}, nil)
	mg := &mergeHoldGate{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { closeOnce(mg.release) })
	f.e.deps.Gate = mg
	f.e.deps.Limits.MaxParallelTasks = 2
	round2 := make(chan struct{})
	round2Release := make(chan struct{})
	t.Cleanup(func() { closeOnce(round2Release) })
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("base.txt", "t1 round 1\n"), nil
		}
		closeOnce(round2)
		select {
		case <-round2Release:
			return writeSubmit("base.txt", "t1 round 2\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.provider.set("T-2/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"other.txt": "moved for t2\n"}))
		return passReview(), nil
	})
	firstPush := true
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if firstPush {
			firstPush = false
			f.moveMain(f.commit(map[string]string{"base.txt": "upstream conflict\n"}))
			return errors.New("non-fast-forward")
		}
		return f.git.PushCommit(ctx, remote, commit, branch)
	}}
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, round2)

	selectExecution(t, f, "task", "start", "G-1/T-2")
	f.tick()
	awaitSignal(t, f.waitCtx, mg.entered)

	closeOnce(round2Release)
	awaitHeld(f, "T-1", "merge")
	j1 := f.e.active[taskKey{"G-1", "T-1"}]
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.tick()
	awaitAttempt(f, j1)
	merges := runsAt(f.runs("T-1"), "merge")
	if len(merges) != 2 || merges[1].Status != "interrupted" || !strings.Contains(merges[1].Result, `"publication_unknown":true`) {
		t.Fatalf("stopped validated retry did not record publication_unknown without blocking: %+v", merges)
	}
	if err := f.e.Tick(f.ctx); err != nil {
		t.Fatalf("Tick failed while merge lock was held: %v", err)
	}
	if f.task("T-1").Status != graph.Running || f.e.active[taskKey{"G-1", "T-1"}] != j1 {
		t.Fatalf("deferred validated stop did not stay stopping: %+v", f.task("T-1"))
	}
	closeOnce(mg.release)
	f.until(func() bool { return f.task("T-1").Status == graph.Paused && f.task("T-2").Status == graph.Done })
	if f.task("T-1").PauseReason != graph.UserStop {
		t.Fatalf("pause reason = %q", f.task("T-1").PauseReason)
	}
}

func checkIdleStopPublicationDeferred(t *testing.T, restart bool) {
	f := prerequisiteFixture(t)
	g := &taskStopGit{Git: f.git, entered: make(chan struct{}), publish: false, unknown: true}
	f.e.deps.Git = g
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	f.cancel()
	awaitAttempt(f, j)
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.deps.Git = f.git
	f.e = New(f.deps)
	if restart {
		addPrerequisite(t, f)
	} else {
		selectExecution(t, f, "task", "stop", "G-1/T-1")
	}
	if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("merge lock already held")
	}
	if err := f.e.Tick(f.ctx); err != nil {
		t.Fatalf("idle stop Tick blocked or failed: %v", err)
	}
	if f.task("T-1").Status != graph.Running || f.e.active[taskKey{"G-1", "T-1"}] != nil {
		t.Fatalf("idle deferred stop changed state or launched job: %+v active=%v", f.task("T-1"), f.e.active[taskKey{"G-1", "T-1"}] != nil)
	}
	f.e.unlockMerge()
	f.tick()
	if restart {
		assertPrerequisiteRestart(t, f, 2, graph.Pending)
	} else if task := f.task("T-1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop {
		t.Fatalf("idle stop did not settle after unlock: %+v", task)
	}
}
