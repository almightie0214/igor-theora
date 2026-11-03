package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"testing"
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
