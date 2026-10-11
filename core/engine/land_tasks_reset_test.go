package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestSyncTaskFailedAttemptAbortsMainMerge(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.e.deps.Limits.MaxAttempts = 1
	main := moveRemoteMain(f, "t1.txt")
	f.provider.set("sync-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Merge conflict")
		return codex.Response{}, codex.ErrContextOverflow
	})
	enableRelease(f)
	landOnce(f)
	f.until(func() bool { return f.task("sync-1").Status == graph.Blocked })
	tree := filepath.Join(f.dir, ".theora", "worktrees", "g1--sync-1--a1")
	if f.git.PendingMerge(f.ctx, tree) {
		t.Fatal("failed sync attempt left pending merge")
	}
	data, err := os.ReadFile(filepath.Join(tree, "t1.txt"))
	if err != nil || string(data) != "implemented\n" {
		t.Fatalf("abort did not restore Goal: %s %v", data, err)
	}
	head, err := f.e.treeHead(f.ctx, tree)
	if err != nil {
		t.Fatal(err)
	}
	yes, err := f.git.IsAncestor(f.ctx, main, head)
	if err != nil || yes {
		t.Fatalf("failed sync committed main: %v %v", yes, err)
	}
}

func TestLandFixLimitUsesTaskOriginNotName(t *testing.T) {
	// Sequential: The named Tasks share one Goal whose landing must add fix-4, not exhaust the cap.
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "fix-1", Touches: []string{"fix-1.txt"}}, {ID: "fix-2", Touches: []string{"fix-2.txt"}}, {ID: "fix-3", Touches: []string{"fix-3.txt"}}}, nil)
	prepareRelease(f)
	f.e.deps.Gate = oneLandFailure{}
	f.provider.set("fix-4/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Choose correction"})), nil
	})
	enableRelease(f)
	f.until(func() bool {
		for _, id := range []string{"fix-1", "fix-2", "fix-3"} {
			for _, run := range runsAt(f.runs(id), "land") {
				if run.Status == "running" {
					continue
				}
				value := releaseValue(t, run)
				if value.FixLimit || value.AddedTask != "fix-4" {
					t.Fatalf("Task name mistaken for generated fix: %s", run.Result)
				}
				return true
			}
		}
		return false
	})
}

func TestInterruptedLandDoesNotStopNextTaskAndLanding(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "land", CandidateCommit: f.task("t1").MergedCommit, Worktree: f.e.releaser().Path(), StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.resetRelease(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := releaseRuns(f); len(got) != 1 || got[0].ID != id || got[0].Status != "interrupted" {
		t.Fatalf("reset land %+v", got)
	}
	task := graph.Task{GoalID: "g1", ID: "t2", Title: "next", Spec: "next task", Touches: []string{"t2.txt"}, Status: graph.ReadyStatus}
	if err := f.db.AddTask(f.ctx, "g1", task); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	enableRelease(f)
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g1"); return err == nil && goal.LandedCommit != "" })
	f.waitJobs()
	if got := runsAt(f.runs("t2"), "land"); len(got) != 1 || releaseValue(t, got[0]).MergedCommit == "" {
		t.Fatalf("next land %+v", got)
	}
}
