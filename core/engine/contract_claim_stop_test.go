package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseClaimStop(t *testing.T) {
	t.Parallel()
	t.Run("after stop snapshot", caseClaimAfterStopSnapshot)
	t.Run("published cleanup", parallelFixtureBubble(checkRestartPublishedCleanup))
	for _, mode := range []string{"active", "engine restart", "returned failure", "holder done before tick"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkClaimStop(t, mode) }))
	}
}

func checkClaimStop(t *testing.T, mode string) {
	f := newFixture(t, controlTasks("T-1", "T-2"), nil)
	holder, releaseHolder := holdControlTask(f, "T-2")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return codex.Response{}, codex.ErrProviderUnavailable
		case <-ctx.Done():
			return writeSubmit("t1.txt", "late submit"), nil
		}
	})
	f.tick()
	awaitSignal(t, f.waitCtx, holder)
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	first := f.runs("T-1")
	before, err := f.db.TaskExecution(f.ctx, ref(j.task))
	designOK(t, err)
	claimCollision(t, f, runsAt(first, "implement")[0].ID, "t2.txt", "G-1", "T-2")
	if mode == "returned failure" {
		close(release)
		out := awaitSignal(t, f.waitCtx, j.done)
		j.done <- out
		if out.err != nil || out.event.Failure != graph.ProviderUnavailable {
			t.Fatal("provider failure did not return before stop", out)
		}
	}
	if mode == "engine restart" {
		f.cancel()
		f.waitJobs()
		f.ctx, f.cancel = context.WithCancel(f.waitCtx)
		t.Cleanup(f.cancel)
		f.e = New(f.deps)
	} else if mode == "holder done before tick" {
		owner := f.e.active[taskKey{"G-1", "T-2"}]
		releaseHolder <- struct{}{}
		awaitAttempt(f, owner)
		// Land the owner before the stop snapshot, without collecting B.
		out := awaitSignal(t, f.waitCtx, owner.done)
		designOK(t, f.e.applyCompleted(f.ctx, owner.task, out))
		delete(f.e.active, taskKey{"G-1", "T-2"})
	}
	// Keep admission off only when the holder has already finished, to expose ready.
	if mode == "holder done before tick" {
		f.e.deps.Switch = &testSwitch{pending: true}
	}
	f.tick()
	if mode != "engine restart" {
		awaitAttempt(f, j)
		f.tick()
	}
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
	assertPrerequisiteNoChoice(t, f)
	after, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if before.Selected != after.Selected || before.Generation != after.Generation {
		t.Fatal("claim restart changed selection", before, after)
	}
	stopped := f.runs("T-1")
	if len(stopped) != len(first) || len(runsAt(stopped, "capture")) != 0 || f.task("T-1").ClaimRestart {
		t.Fatal("stop opened another stage or retained current restart", stopped)
	}
	if mode != "holder done before tick" {
		resumeAfterClaimStop(t, f, mode, holder, releaseHolder)
	}
}

func resumeAfterClaimStop(t *testing.T, f *fixture, mode string, holder <-chan struct{}, releaseHolder chan<- struct{}) {
	if got := readState(t, f).TouchWaits["G-1/T-1"]; !reflect.DeepEqual(got, []string{"G-1/T-2"}) {
		t.Fatal("waiting claim holder missing", got)
	}
	// A subsequent tick must not consume another attempt or resume old stages.
	f.tick()
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
	fresh, releaseFresh := holdControlTask(f, "T-1")
	if mode == "engine restart" {
		awaitSignal(t, f.waitCtx, holder)
	}
	owner := f.e.active[taskKey{"G-1", "T-2"}]
	releaseHolder <- struct{}{}
	awaitAttempt(f, owner)
	f.tick()
	awaitSignal(t, f.waitCtx, fresh)
	prepares := runsAt(f.runs("T-1"), "prepare")
	if len(prepares) != 2 || prepares[1].Attempt != 2 || prepares[1].Round != 1 || prepares[1].Worktree == prepares[0].Worktree || resumeBase(prepares[1]) != f.task("T-2").MergedCommit {
		t.Fatal("claim restart did not prepare from landed head", prepares)
	}
	j := f.e.active[taskKey{"G-1", "T-1"}]
	releaseFresh <- struct{}{}
	awaitAttempt(f, j)
	f.done()
}

func claimCollision(t *testing.T, f *fixture, run int64, path, goal, task string) {
	t.Helper()
	holders, err := f.db.ClaimPaths(f.ctx, run, []string{path}, nil, f.clock.Now())
	designOK(t, err)
	if len(holders) != 1 || holders[0].GoalID != goal || holders[0].ID != task || !f.task("T-1").ClaimRestart {
		t.Fatal("fixture did not persist claim collision", holders, f.task("T-1"))
	}
}

type claimFinishGit struct {
	Git
	fail      bool
	calls     int
	afterPush func()
}

func (g *claimFinishGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	err := g.Git.PushCommit(ctx, remote, commit, branch)
	g.afterPush()
	return err
}

func (g *claimFinishGit) RemoveWorktree(ctx context.Context, path, branch string) error {
	if strings.Contains(branch, "/T-1/") {
		g.calls++
		if g.fail {
			return errors.New("published worktree cleanup failed")
		}
	}
	return g.Git.RemoveWorktree(ctx, path, branch)
}

func checkRestartPublishedCleanup(t *testing.T) {
	f := prerequisiteFixture(t)
	published := &taskStopGit{Git: f.git, entered: make(chan struct{}), publish: true}
	release := make(chan struct{}, 1)
	defer close(release)
	cleanup := &claimFinishGit{Git: published, fail: true, afterPush: func() { <-release }}
	f.e.deps.Git = cleanup
	f.tick()
	awaitSignal(t, f.waitCtx, published.entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	addPrerequisite(t, f)
	f.tick()
	release <- struct{}{}
	awaitAttempt(f, j)
	err := f.e.collect(f.ctx)
	if err == nil || !strings.Contains(err.Error(), "published worktree cleanup failed") || !j.restartStop {
		t.Fatal("fixture did not fail post-publication cleanup after restart stop", err)
	}
	done, runs := f.task("T-1"), f.runs("T-1")
	if done.Status != graph.Done || done.Attempt != 1 || done.MergedCommit == "" {
		t.Fatal("cleanup failed before the success lifecycle was stored", done)
	}
	retained := f.e.active[taskKey{"G-1", "T-1"}] != nil
	cleanup.fail = false
	if err := f.e.collect(f.ctx); err != nil || retained {
		t.Fatal("success was retained or reapplied after post-transition failure", retained, err)
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal("final collection reapplied published success", err)
	}
	if !reflect.DeepEqual(done, f.task("T-1")) || !reflect.DeepEqual(runs, f.runs("T-1")) || published.calls != 1 || cleanup.calls != 1 {
		t.Fatal("collection repeated successful lifecycle or publication", f.task("T-1"), cleanup.calls, published.calls)
	}
}

// The holder's prerequisite ancestry is read after RunningTasks. The claimant
// itself has no prerequisite, so only its claim can retire the failed attempt.
type claimSnapshotGit struct {
	Git
	once          sync.Once
	afterSnapshot func()
}

func (g *claimSnapshotGit) IsAncestor(ctx context.Context, from, to string) (bool, error) {
	g.once.Do(g.afterSnapshot)
	return g.Git.IsAncestor(ctx, from, to)
}

func caseClaimAfterStopSnapshot(t *testing.T) {
	for _, fault := range []string{"none", "cleanup", "restart write", "answer wait", "answer wait user stop"} {
		t.Run(fault, parallelFixtureBubble(func(t *testing.T) { checkClaimAfterStopSnapshot(t, fault) }))
	}
}

func checkClaimAfterStopSnapshot(t *testing.T, fault string) {
	f := newFixture(t, controlTasks("T-1", "T-2", "T-3"), []graph.Edge{{From: "T-3", To: "T-2"}})
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-3")
	f.until(func() bool { return f.task("T-3").Status == graph.Done })
	selectExecution(t, f, "goal", "start", "G-1")
	holder, releaseHolder := holdControlTask(f, "T-2")
	ready, finish, want := claimSnapshotWorker(t, f, strings.HasPrefix(fault, "answer wait"))
	f.tick()
	ready()
	awaitSignal(t, f.waitCtx, holder)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	before := f.runs("T-1")
	claimed := make(chan struct{})
	var returned []store.Run
	f.e.deps.Git = &claimSnapshotGit{Git: f.git, afterSnapshot: func() {
		claimCollision(t, f, runsAt(before, "implement")[0].ID, "t2.txt", "G-1", "T-2")
		finish()
		out := awaitSignal(t, f.waitCtx, j.done)
		j.done <- out
		if out.err != nil || out.event != want || j.restartStop {
			t.Fatal("snapshot race did not return an unmarked nonconsuming failure", out)
		}
		returned = f.runs("T-1")
		injectClaimStopFault(t, f, fault)
		if fault == "answer wait user stop" {
			selectExecution(t, f, "task", "stop", "G-1/T-1")
		}
		close(claimed)
	}}
	err := f.e.Tick(f.ctx)
	awaitSignal(t, f.waitCtx, claimed)
	if fault == "cleanup" || fault == "restart write" {
		checkClaimStopFault(t, f, j, fault, err)
		f.tick()
	} else {
		designOK(t, err)
	}
	if fault == "answer wait user stop" {
		if task := f.task("T-1"); task.Attempt != 1 || task.Status != graph.Paused || task.PauseReason != graph.UserStop {
			t.Fatal("late claim overrode user stop", task)
		}
		return
	}
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
	assertPrerequisiteNoChoice(t, f)
	if got := f.runs("T-1"); len(got) != len(before) || !reflect.DeepEqual(got, returned) {
		t.Fatal("late claim reopened a stage or rewrote the returned failure", got)
	}
	resumeAfterClaimStop(t, f, "after snapshot", holder, releaseHolder)
}

func claimSnapshotWorker(t *testing.T, f *fixture, answer bool) (ready, finish func(), want graph.Event) {
	if answer {
		entered := make(chan time.Duration, 10)
		f.e.deps.Clock = answerClock{f.clock, entered}
		f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if err := seedHumanQuestion(f, req.RunID); err != nil {
				return codex.Response{}, err
			}
			return response(toolCall("wait_answer", map[string]any{})), nil
		})
		return func() { awaitSignal(t, f.waitCtx, entered) }, func() { f.clock.advance(20 * time.Minute) }, graph.Event{Kind: graph.AnswerWaitExpired}
	}
	entered, fail := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-fail:
			return codex.Response{}, codex.ErrProviderUnavailable
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return func() { awaitSignal(t, f.waitCtx, entered) }, func() { close(fail) }, graph.Event{Kind: graph.AttemptFailed, Failure: graph.ProviderUnavailable}
}

func injectClaimStopFault(t *testing.T, f *fixture, fault string) {
	switch fault {
	case "cleanup":
		designOK(t, os.RemoveAll(filepath.Join(f.dir, ".theora", "tmp")))
		f.write(".theora/tmp", "not a directory")
	case "restart write":
		scopeSQL(t, f, `CREATE TRIGGER reject_late_claim_restart BEFORE UPDATE ON tasks WHEN NEW.id='T-1' AND NEW.attempt=2 BEGIN SELECT RAISE(ABORT,'late claim restart failed'); END`)
	}
}

func checkClaimStopFault(t *testing.T, f *fixture, j *job, fault string, err error) {
	t.Helper()
	want := "run temp root is not a directory"
	if fault == "restart write" {
		want = "late claim restart failed"
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatal("stop fault hidden", err)
	}
	if f.e.active[taskKey{"G-1", "T-1"}] != j || !j.restartStop || f.task("T-1").Attempt != 1 || f.task("T-1").Status != graph.Running {
		t.Fatal("failed stop lost job ownership or advanced attempt", f.task("T-1"))
	}
	out := awaitSignal(t, f.waitCtx, j.done)
	j.done <- out
	if out.err != nil || out.event.Failure != graph.ProviderUnavailable {
		t.Fatal("failed stop lost original result", out)
	}
	if fault == "cleanup" {
		designOK(t, os.Remove(filepath.Join(f.dir, ".theora", "tmp")))
	} else {
		scopeSQL(t, f, "DROP TRIGGER reject_late_claim_restart")
	}
}

func caseClaimChoiceRace(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"moved", "definition changed", "unmarked moved", "unmarked changed", "write error"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkClaimChoiceRace(t, mode) }))
	}
}

func checkClaimChoiceRace(t *testing.T, mode string) {
	f, _, source := splitRetryFixture(t, "id corrected")
	old := f.task("T-1")
	addExecutionGoal(t, f, "G-2", []graph.Task{{ID: "T-2", Touches: []string{"vendor/"}}}, nil)
	holder, _ := holdControlTask(f, "T-2")
	r := graph.TaskRef{GoalID: "G-2", ID: "T-2"}
	designOK(t, f.e.transition(f.ctx, reviewTask(f, "G-2", "T-2"), graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true}))
	designOK(t, f.e.start(f.ctx, r))
	awaitSignal(t, f.waitCtx, holder)
	if !strings.HasPrefix(mode, "unmarked") {
		run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: old.Attempt, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
		designOK(t, err)
		claimCollision(t, f, run, "vendor/", "G-2", "T-2")
		designOK(t, f.db.FinishRun(f.ctx, run, "interrupted", graph.Interrupted, "{}", f.clock.Now()))
	}
	reached, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	var once sync.Once
	original := f.e.deps.AfterWake
	f.e.deps.AfterWake = func() {
		original()
		children, err := f.db.LaneRuns(f.ctx, source)
		if err == nil && len(children) == 1 && children[0].Status == "succeeded" {
			once.Do(func() { close(reached); <-release })
		}
	}
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(old)))
	j := f.e.active[taskKey{"G-1", "T-1"}]
	awaitSignal(t, f.waitCtx, reached)
	switch mode {
	case "moved":
		designOK(t, f.db.RestartAttempt(f.ctx, ref(old), old.Attempt, f.clock.Now()))
	case "unmarked moved":
		// Seed a moved execution without prerequisites or collision provenance.
		scopeSQL(t, f, "UPDATE tasks SET attempt=attempt+1,status='ready' WHERE goal_id='G-1' AND id='T-1'")
	case "definition changed", "unmarked changed":
		_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","update":[{"id":"T-1","spec":"changed definition"}]}`), "human")
		designOK(t, err)
	case "write error":
		scopeSQL(t, f, `CREATE TRIGGER reject_claim_split BEFORE INSERT ON tasks WHEN NEW.goal_id='G-1' AND NEW.id!='T-1' BEGIN SELECT RAISE(ABORT,'claim split write failed'); END`)
	}
	before, runs := f.task("T-1"), f.runs("T-1")
	decisions, err := f.db.Decisions(f.ctx, ref(old))
	designOK(t, err)
	if len(decisions) != 1 {
		t.Fatal("split decision not saved before race", decisions)
	}
	// Exercise the very writer about to run in the worker, not a fabricated error.
	want := checkClaimRaceWriter(t, f, old, source, decisions[0].Seq, mode)
	close(release)
	out := awaitSignal(t, f.waitCtx, j.done)
	j.done <- out
	checkClaimRaceCollection(t, f, mode, out, old, before, runs, source, want)
}

func checkClaimRaceWriter(t *testing.T, f *fixture, old graph.Task, source, decision int64, mode string) error {
	want := store.ErrFailureSourceChanged
	if strings.Contains(mode, "moved") {
		want = store.ErrAttemptMoved
	}
	writerErr := f.db.ApplyAttemptSplit(f.ctx, ref(old), source, decision, f.clock.Now())
	checkClaimRaceError(t, writerErr, want, mode)
	return want
}

func checkClaimRaceError(t *testing.T, err, want error, mode string) {
	t.Helper()
	if mode == "write error" {
		if err == nil || !strings.Contains(err.Error(), "claim split write failed") {
			t.Fatal("fault did not reach split writer", err)
		}
	} else if !errors.Is(err, want) {
		t.Fatal("wrong actual writer refusal", err, want)
	}
}

func checkClaimRaceCollection(t *testing.T, f *fixture, mode string, out outcome, old, before graph.Task, runs []store.Run, source int64, want error) {
	success := mode == "moved" || mode == "definition changed"
	if success && (out.err != nil || !out.restartStop) {
		t.Fatal("claim-invalidated writer did not converge to restart", out)
	}
	if !success && out.err == nil {
		t.Fatal("unrelated writer failure hidden", out)
	}
	err := f.e.Tick(f.ctx)
	if success {
		designOK(t, err)
		assertPrerequisiteRestart(t, f, old.Attempt+1, graph.ReadyStatus)
		if mode == "moved" && !reflect.DeepEqual(before, f.task("T-1")) {
			t.Fatal("old job changed already moved attempt", before, f.task("T-1"))
		}
	} else {
		checkClaimRaceError(t, err, want, mode)
	}
	if !reflect.DeepEqual(runs, f.runs("T-1")) || countAttemptAdvice(t, f, source, true) != 0 {
		t.Fatal("collection opened a run or applied retired choice", f.runs("T-1"))
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 {
		t.Fatal("claim stop wrote another failure notice", notices)
	}
}
