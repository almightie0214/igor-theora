package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseGoalReviewStopBeforePoll(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"collect", "reset"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {

			testGoalReviewStopBeforePoll(t, mode)
		}))
	}
}

func testGoalReviewStopBeforePoll(t *testing.T, mode string) {
	f := newFixture(t, twoReviewTasks(), nil)
	clearSelection(t, f)
	selectExecution(t, f, "project", "start", "")
	entered := make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return passReview(), nil
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.e.goalReview != nil })
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.goalReview
	selectExecution(t, f, "task", "stop", "g1/goal-review")
	stoppedState, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: "goal-review"})
	if err != nil {
		t.Fatal(err)
	}
	f.cancel()
	f.waitJobs()
	j.mu.Lock()
	stopped := j.userStop
	j.mu.Unlock()
	if stopped {
		t.Fatal("fixture already polled the stop")
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	if task := f.task("goal-review"); task.Status != graph.ReadyStatus || task.Attempt != 0 {
		t.Fatalf("fixture already finalized interruption: %+v", task)
	}
	path := filepath.Join(f.dir, ".theora", "worktrees", "release")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("worker did not finish snapshot cleanup: %v", err)
	}
	if mode == "reset" {
		f.e = New(f.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
	} else {
		f.tick()
	}
	runs := f.runs("goal-review")
	if task := f.task("goal-review"); task.Status != graph.Paused || task.Attempt != 0 || len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatalf("saved stop lost after parent exit: %+v %+v", task, runs)
	}
	state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: "goal-review"})
	if err != nil || state.Selected || state.Generation != stoppedState.Generation {
		t.Fatalf("finalization changed stop selection: %+v %v", state, err)
	}
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	checkGoalReviewRestart(t, f, false, stoppedState.Generation+1)
}

func checkGoalReviewRestart(t *testing.T, f *fixture, fix bool, generation int64) {
	task := f.task("goal-review")
	runs := f.runs(task.ID)
	wantAttempt, wantImplement := 0, 0
	if fix {
		wantAttempt, wantImplement = 1, 1
	}
	if task.Attempt != wantAttempt || f.provider.count("goal-review/implementer") != wantImplement || len(runsAt(runs, "goal_review")) != 2 {
		t.Fatalf("wrong review restart path: %+v %+v", task, runs)
	}
	if !fix {
		if len(runs) != 2 || runs[0].Status != "interrupted" || runs[1].Status != "succeeded" {
			t.Fatalf("review-only restart made attempt stages: %+v", runs)
		}
		path, _ := f.e.taskTree(task, 1)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("implementation worktree created: %v", err)
		}
	}
	state, err := f.db.TaskExecution(f.ctx, ref(task))
	if err != nil || !state.Selected || state.Generation != generation {
		t.Fatalf("late stop overwrote latest start: %+v %v", state, err)
	}
}

func TestGoalReviewRepeatFailure(t *testing.T) {
	t.Parallel()
	t.Run("same-failure-stops-notifies-and-start-restarts", parallelFixtureBubble(checkGoalReviewSameFailureStops))
	t.Run("different-failure-restarts-once", parallelFixtureBubble(checkGoalReviewDifferentFailureRestarts))
	t.Run("head-advance-restarts", parallelFixtureBubble(checkGoalReviewHeadAdvanceRestarts))
	t.Run("provider-unavailable-keeps-backoff", parallelFixtureBubble(checkGoalReviewProviderBackoff))
	t.Run("goal-head-failure-stops-and-recovers", parallelFixtureBubble(checkGoalReviewHeadFailureStops))
	t.Run("stopped-review-survives-later-head-error", parallelFixtureBubble(checkGoalReviewStoppedLaterHeadError))
}

func seedDoneReviewFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, twoReviewTasks(), nil)
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	selectExecution(t, f, "task", "start", "g1/t2")
	f.until(func() bool { return f.task("t1").Status == graph.Done && f.task("t2").Status == graph.Done })
	return f
}

func noSubmitResponse() codex.Response {
	return response(codex.Item{Kind: "message", Role: "assistant", Text: "stopped without submit_review"})
}

func runOrdinal() func(string) int {
	order := map[string]int{}
	return func(runID string) int {
		if n, ok := order[runID]; ok {
			return n
		}
		n := len(order)
		order[runID] = n
		return n
	}
}

func checkGoalReviewSameFailureStops(t *testing.T) {
	f := seedDoneReviewFixture(t)
	which := runOrdinal()
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if which(req.RunID) < 2 {
			return noSubmitResponse(), nil
		}
		return passReview(), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	// Repeated ticks and a fresh Engine must not start a third run or duplicate the notice.
	f.tick()
	f.tick()
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.tick()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 2 || runs[0].Failure != graph.NoProgress || runs[1].Failure != graph.NoProgress || f.e.goalReview != nil {
		t.Fatalf("same failure did not halt after 2 runs: %+v active=%v", runs, f.e.goalReview)
	}
	requireGoalReviewStopNotice(t, f, "g1", graph.NoProgress, runs[1].ID)
	// User start bumps command_generation and allows a new Goal review run.
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	runs = runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 3 || runs[2].Status != "succeeded" || f.task("goal-review").Status != graph.Done {
		t.Fatalf("user start did not restart stopped goal review: %+v task=%+v", runs, f.task("goal-review"))
	}
}

func requireGoalReviewStopNotice(t *testing.T, f *fixture, goalID string, wantFailure graph.Failure, runID int64) {
	t.Helper()
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(notices) != 1 {
		t.Fatalf("stop notices = %+v, want 1", notices)
	}
	n := notices[0]
	if n.GoalID != goalID || n.TaskID != "goal-review" || n.Failure != string(wantFailure) || n.SourceRun != runID || n.Choice != "goal_review_stopped" {
		t.Fatalf("stop notice = %+v", n)
	}
}

func checkGoalReviewDifferentFailureRestarts(t *testing.T) {
	f := seedDoneReviewFixture(t)
	which := runOrdinal()
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		switch which(req.RunID) {
		case 0:
			return noSubmitResponse(), nil
		case 1:
			return codex.Response{}, codex.ErrContextOverflow
		default:
			return passReview(), nil
		}
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 3 || runs[0].Failure != graph.NoProgress || runs[1].Failure != graph.ContextOverflow || runs[2].Status != "succeeded" {
		t.Fatalf("different failure did not restart once: %+v", runs)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	if err != nil || len(notices) != 0 {
		t.Fatalf("unexpected stop notice after different failures: %+v %v", notices, err)
	}
}

func checkGoalReviewHeadAdvanceRestarts(t *testing.T) {
	f := seedDoneReviewFixture(t)
	which := runOrdinal()
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if which(req.RunID) < 2 {
			return noSubmitResponse(), nil
		}
		return passReview(), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	f.tick()
	if len(runsAt(f.runs("goal-review"), "goal_review")) != 2 {
		t.Fatal("expected halt before head advance")
	}
	next := f.commit(map[string]string{"extra.txt": "new head\n"})
	f.moveMain(next)
	f.done()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 3 || runs[2].Status != "succeeded" || f.task("goal-review").Status != graph.Done {
		t.Fatalf("head advance did not restart goal review: %+v", runs)
	}
}

func checkGoalReviewProviderBackoff(t *testing.T) {
	f := seedDoneReviewFixture(t)
	which := runOrdinal()
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if which(req.RunID) < 2 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		return passReview(), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 1 && runs[0].Status == "failed"
	})
	f.waitJobs()
	f.clock.advance(time.Minute)
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	if err != nil || len(notices) != 0 {
		t.Fatalf("provider outage produced stop notice: %+v %v", notices, err)
	}
	f.clock.advance(2 * time.Minute)
	f.done()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 3 || runs[0].Failure != graph.ProviderUnavailable || runs[1].Failure != graph.ProviderUnavailable || runs[2].Status != "succeeded" {
		t.Fatalf("provider outage did not follow backoff restart: %+v", runs)
	}
}

type headFailGit struct {
	Git
	mu   sync.Mutex
	fail bool
}

func (g *headFailGit) setFail(fail bool) {
	g.mu.Lock()
	g.fail = fail
	g.mu.Unlock()
}

func (g *headFailGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	g.mu.Lock()
	fail := g.fail
	g.mu.Unlock()
	if fail {
		return "", errors.New("remote tracking ref unavailable")
	}
	return g.Git.RemoteHead(ctx, remote, branch)
}

func checkGoalReviewHeadFailureStops(t *testing.T) {
	f := seedDoneReviewFixture(t)
	git := &headFailGit{Git: f.git, fail: true}
	f.deps.Git = git
	f.e.deps.Git = git
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	// Repeated ticks and a fresh Engine must halt without failing Tick or spawning run 3.
	f.tick()
	f.tick()
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.tick()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 2 || runs[0].Failure != graph.InternalError || runs[1].Failure != graph.InternalError || f.e.goalReview != nil || f.provider.count("goal-review/reviewer") != 0 {
		t.Fatalf("repeated goalHead failure did not halt: %+v active=%v calls=%d", runs, f.e.goalReview, f.provider.count("goal-review/reviewer"))
	}
	requireGoalReviewStopNotice(t, f, "g1", graph.InternalError, runs[1].ID)
	// Once goalHead recovers, head differs from empty recorded head and review resumes automatically.
	git.setFail(false)
	f.done()
	runs = runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 3 || runs[2].Status != "succeeded" || f.task("goal-review").Status != graph.Done {
		t.Fatalf("goal review did not resume after goalHead recovery: %+v task=%+v", runs, f.task("goal-review"))
	}
}

func checkGoalReviewStoppedLaterHeadError(t *testing.T) {
	f := seedDoneReviewFixture(t)
	git := &headFailGit{Git: f.git}
	f.deps.Git = git
	f.e.deps.Git = git
	which := runOrdinal()
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if which(req.RunID) < 2 {
			return noSubmitResponse(), nil
		}
		return passReview(), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	f.tick()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	requireGoalReviewStopNotice(t, f, "g1", graph.NoProgress, runs[1].ID)
	// A later goalHead failure on an already-stopped review must not fail Tick or trigger a restart.
	git.setFail(true)
	f.tick()
	f.tick()
	if got := runsAt(f.runs("goal-review"), "goal_review"); len(got) != 2 || f.e.goalReview != nil {
		t.Fatalf("later goalHead failure restarted stopped review: %+v active=%v", got, f.e.goalReview)
	}
	requireGoalReviewStopNotice(t, f, "g1", graph.NoProgress, runs[1].ID)
	// Recovering goalHead and issuing user start resumes and finishes cleanly.
	git.setFail(false)
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	if got := runsAt(f.runs("goal-review"), "goal_review"); len(got) != 3 || got[2].Status != "succeeded" {
		t.Fatalf("start after transient head error did not finish: %+v", got)
	}
}
