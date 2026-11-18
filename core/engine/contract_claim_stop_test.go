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
	f := newFixture(t, controlTasks("t1", "wait"), nil)
	holder, releaseHolder := holdControlTask(f, "wait")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
	j := f.e.active[taskKey{"g1", "t1"}]
	first := f.runs("t1")
	before, err := f.db.TaskExecution(f.ctx, ref(j.task))
	designOK(t, err)
	claimCollision(t, f, runsAt(first, "implement")[0].ID, "wait.txt", "g1", "wait")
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
		owner := f.e.active[taskKey{"g1", "wait"}]
		releaseHolder <- struct{}{}
		awaitAttempt(f, owner)
		// Land the owner before the stop snapshot, without collecting B.
		out := awaitSignal(t, f.waitCtx, owner.done)
		designOK(t, f.e.applyCompleted(f.ctx, owner.task, out))
		delete(f.e.active, taskKey{"g1", "wait"})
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
	after, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if before.Selected != after.Selected || before.Generation != after.Generation {
		t.Fatal("claim restart changed selection", before, after)
	}
	stopped := f.runs("t1")
	if len(stopped) != len(first) || len(runsAt(stopped, "capture")) != 0 || f.task("t1").ClaimRestart {
		t.Fatal("stop opened another stage or retained current restart", stopped)
	}
	if mode != "holder done before tick" {
		resumeAfterClaimStop(t, f, mode, holder, releaseHolder)
	}
}

func resumeAfterClaimStop(t *testing.T, f *fixture, mode string, holder <-chan struct{}, releaseHolder chan<- struct{}) {
	if got := readState(t, f).TouchWaits["g1/t1"]; !reflect.DeepEqual(got, []string{"g1/wait"}) {
		t.Fatal("waiting claim holder missing", got)
	}
	// A subsequent tick must not consume another attempt or resume old stages.
	f.tick()
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
	fresh, releaseFresh := holdControlTask(f, "t1")
	if mode == "engine restart" {
		awaitSignal(t, f.waitCtx, holder)
	}
	owner := f.e.active[taskKey{"g1", "wait"}]
	releaseHolder <- struct{}{}
	awaitAttempt(f, owner)
	f.tick()
	awaitSignal(t, f.waitCtx, fresh)
	prepares := runsAt(f.runs("t1"), "prepare")
	if len(prepares) != 2 || prepares[1].Attempt != 2 || prepares[1].Round != 1 || prepares[1].Worktree == prepares[0].Worktree || resumeBase(prepares[1]) != f.task("wait").MergedCommit {
		t.Fatal("claim restart did not prepare from landed head", prepares)
	}
	j := f.e.active[taskKey{"g1", "t1"}]
	releaseFresh <- struct{}{}
	awaitAttempt(f, j)
	f.done()
}

func claimCollision(t *testing.T, f *fixture, run int64, path, goal, task string) {
	t.Helper()
	holders, err := f.db.ClaimPaths(f.ctx, run, []string{path}, nil, f.clock.Now())
	designOK(t, err)
	if len(holders) != 1 || holders[0].GoalID != goal || holders[0].ID != task || !f.task("t1").ClaimRestart {
		t.Fatal("fixture did not persist claim collision", holders, f.task("t1"))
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
	if strings.Contains(branch, "/t1/") {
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
	j := f.e.active[taskKey{"g1", "t1"}]
	addPrerequisite(t, f)
	f.tick()
	release <- struct{}{}
	awaitAttempt(f, j)
	err := f.e.collect(f.ctx)
	if err == nil || !strings.Contains(err.Error(), "published worktree cleanup failed") || !j.restartStop {
		t.Fatal("fixture did not fail post-publication cleanup after restart stop", err)
	}
	done, runs := f.task("t1"), f.runs("t1")
	if done.Status != graph.Done || done.Attempt != 1 || done.MergedCommit == "" {
		t.Fatal("cleanup failed before the success lifecycle was stored", done)
	}
	retained := f.e.active[taskKey{"g1", "t1"}] != nil
	cleanup.fail = false
	if err := f.e.collect(f.ctx); err != nil || retained {
		t.Fatal("success was retained or reapplied after post-transition failure", retained, err)
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal("final collection reapplied published success", err)
	}
	if !reflect.DeepEqual(done, f.task("t1")) || !reflect.DeepEqual(runs, f.runs("t1")) || published.calls != 1 || cleanup.calls != 1 {
		t.Fatal("collection repeated successful lifecycle or publication", f.task("t1"), cleanup.calls, published.calls)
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
	f := newFixture(t, controlTasks("t1", "wait", "prior"), []graph.Edge{{From: "prior", To: "wait"}})
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/prior")
	f.until(func() bool { return f.task("prior").Status == graph.Done })
	selectExecution(t, f, "goal", "start", "g1")
	holder, releaseHolder := holdControlTask(f, "wait")
	ready, finish, want := claimSnapshotWorker(t, f, strings.HasPrefix(fault, "answer wait"))
	f.tick()
	ready()
	awaitSignal(t, f.waitCtx, holder)
	j := f.e.active[taskKey{"g1", "t1"}]
	before := f.runs("t1")
	claimed := make(chan struct{})
	var returned []store.Run
	f.e.deps.Git = &claimSnapshotGit{Git: f.git, afterSnapshot: func() {
		claimCollision(t, f, runsAt(before, "implement")[0].ID, "wait.txt", "g1", "wait")
		finish()
		out := awaitSignal(t, f.waitCtx, j.done)
		j.done <- out
		if out.err != nil || out.event != want || j.restartStop {
			t.Fatal("snapshot race did not return an unmarked nonconsuming failure", out)
		}
		returned = f.runs("t1")
		injectClaimStopFault(t, f, fault)
		if fault == "answer wait user stop" {
			selectExecution(t, f, "task", "stop", "g1/t1")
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
		if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.Paused || task.PauseReason != graph.UserStop {
			t.Fatal("late claim overrode user stop", task)
		}
		return
	}
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
	assertPrerequisiteNoChoice(t, f)
	if got := f.runs("t1"); len(got) != len(before) || !reflect.DeepEqual(got, returned) {
		t.Fatal("late claim reopened a stage or rewrote the returned failure", got)
	}
	resumeAfterClaimStop(t, f, "after snapshot", holder, releaseHolder)
}

func claimSnapshotWorker(t *testing.T, f *fixture, answer bool) (ready, finish func(), want graph.Event) {
	if answer {
		entered := make(chan time.Duration, 10)
		f.e.deps.Clock = answerClock{f.clock, entered}
		f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if err := seedHumanQuestion(f, req.RunID); err != nil {
				return codex.Response{}, err
			}
			return response(toolCall("wait_answer", map[string]any{})), nil
		})
		return func() { awaitSignal(t, f.waitCtx, entered) }, func() { f.clock.advance(20 * time.Minute) }, graph.Event{Kind: graph.AnswerWaitExpired}
	}
	entered, fail := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
		scopeSQL(t, f, `CREATE TRIGGER reject_late_claim_restart BEFORE UPDATE ON tasks WHEN NEW.id='t1' AND NEW.attempt=2 BEGIN SELECT RAISE(ABORT,'late claim restart failed'); END`)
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
	if f.e.active[taskKey{"g1", "t1"}] != j || !j.restartStop || f.task("t1").Attempt != 1 || f.task("t1").Status != graph.Running {
		t.Fatal("failed stop lost job ownership or advanced attempt", f.task("t1"))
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
	old := f.task("t1")
	addExecutionGoal(t, f, "owner", []graph.Task{{ID: "wait", Touches: []string{"vendor/"}}}, nil)
	holder, _ := holdControlTask(f, "wait")
	r := graph.TaskRef{GoalID: "owner", ID: "wait"}
	designOK(t, f.e.transition(f.ctx, reviewTask(f, "owner", "wait"), graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true}))
	designOK(t, f.e.start(f.ctx, r))
	awaitSignal(t, f.waitCtx, holder)
	if !strings.HasPrefix(mode, "unmarked") {
		run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: old.Attempt, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
		designOK(t, err)
		claimCollision(t, f, run, "vendor/", "owner", "wait")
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
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(old)))
	j := f.e.active[taskKey{"g1", "t1"}]
	awaitSignal(t, f.waitCtx, reached)
	switch mode {
	case "moved":
		designOK(t, f.db.RestartAttempt(f.ctx, ref(old), old.Attempt, f.clock.Now()))
	case "unmarked moved":
		// Seed a moved execution without prerequisites or collision provenance.
		scopeSQL(t, f, "UPDATE tasks SET attempt=attempt+1,status='ready' WHERE goal_id='g1' AND id='t1'")
	case "definition changed", "unmarked changed":
		_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","update":[{"id":"t1","spec":"changed definition"}]}`), "human")
		designOK(t, err)
	case "write error":
		scopeSQL(t, f, `CREATE TRIGGER reject_claim_split BEFORE INSERT ON tasks WHEN NEW.id='small' BEGIN SELECT RAISE(ABORT,'claim split write failed'); END`)
	}
	before, runs := f.task("t1"), f.runs("t1")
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
		if mode == "moved" && !reflect.DeepEqual(before, f.task("t1")) {
			t.Fatal("old job changed already moved attempt", before, f.task("t1"))
		}
	} else {
		checkClaimRaceError(t, err, want, mode)
	}
	if !reflect.DeepEqual(runs, f.runs("t1")) || countAttemptAdvice(t, f, source, true) != 0 {
		t.Fatal("collection opened a run or applied retired choice", f.runs("t1"))
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 1 {
		t.Fatal("claim stop wrote another failure notice", notices)
	}
}
