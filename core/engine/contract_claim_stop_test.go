package engine

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseClaimStop(t *testing.T) {
	t.Parallel()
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
