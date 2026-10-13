package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2ENoLandRunOrSyncTask(t *testing.T) {
	t.Parallel()
	tasks := oneTask()
	tasks[0].Touches = []string{"base.txt"}
	f := newGitFixture(t, tasks, nil)
	f.e.deps.Limits.MaxParallelTasks = 2
	// Both Tasks declare the shared file and may run concurrently.
	f.e.deps.Limits.SharedPaths = append(f.e.deps.Limits.SharedPaths, "base.txt")
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Second Goal", Spec: "Same file", Issue: 9}, []graph.Task{{GoalID: "g2", ID: "b", Title: "Second", Spec: "Same file", Status: graph.ReadyStatus, Touches: []string{"base.txt"}}}, nil); err != nil {
		t.Fatal(err)
	}
	h := &testHosting{f: f}
	f.e.deps.Hosting = h
	entered := make(chan struct{})
	permit := make(chan struct{})
	defer func() {
		select {
		case <-permit:
		default:
			close(permit)
		}
	}()
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "first Goal\n"), nil
	})
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		select {
		case <-entered:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		return passReview(), nil
	})
	f.provider.set("b/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			return writeSubmit("base.txt", "second Goal\n"), nil
		}
		requireText(t, requestText(req), "# Round 2", "# Merge conflict", "base.txt")
		return writeSubmit("base.txt", "both Goals\n"), nil
	})
	f.provider.set("b/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			select {
			case <-permit:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return passReview(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	close(permit)
	f.until(func() bool {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g2", ID: "b"})
		return err == nil && task.Status == graph.Done
	})
	for i := 0; i < 3; i++ {
		f.tick()
	}
	assertGoalTaskHistory(t, f)
	if f.gitCmd("show", "fixture/main:base.txt") != "both Goals" {
		t.Fatal("resolved tree not on main")
	}
	calls, _ := h.snapshot()
	if strings.Contains(calls, "review") || strings.Contains(calls, "sync") {
		t.Fatal(calls)
	}
}

func assertGoalTaskHistory(t *testing.T, f *fixture) {
	for _, goal := range []string{"g1", "g2"} {
		tasks, err := f.db.Tasks(f.ctx, goal)
		if err != nil || len(tasks) != 1 {
			t.Fatal(tasks, err)
		}
		task := tasks[0]
		if task.Status != graph.Done || strings.HasPrefix(task.ID, "sync-") {
			t.Fatal(task)
		}
		runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: goal, ID: task.ID}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range runs {
			if run.Stage == "land" || run.Stage == "release" {
				t.Fatal(run)
			}
		}
		if goal == "g2" {
			assertConflictRounds(t, runs)
		}
	}
}

func assertConflictRounds(t *testing.T, runs []store.Run) {
	if len(runsAt(runs, "implement")) != 2 || len(runsAt(runs, "review")) != 2 {
		t.Fatal(runs)
	}
	conflict := false
	for _, run := range runs {
		if run.Failure == graph.MergeConflict {
			conflict = true
		}
	}
	if !conflict {
		t.Fatal("no conflict round", runs)
	}
}
