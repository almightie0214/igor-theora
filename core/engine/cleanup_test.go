package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2ECleanupFailureKeepsMergedTaskDone(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, []graph.Task{{ID: "t1"}, {ID: "t2"}}, []graph.Edge{{From: "t1", To: "t2"}})
	path := filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		// Ownership mismatch causes real gitops cleanup to reject deletion after merge.
		if err := os.WriteFile(path+".owner", []byte("theora/different/task/a1"), 0600); err != nil {
			return codex.Response{}, err
		}
		return passReview(), nil
	})
	f.tick()
	f.waitJobs()
	if err := f.e.Run(f.ctx); err == nil {
		t.Fatal("cleanup error was hidden")
	}
	task := f.task("t1")
	if task.Status != graph.Done || task.MergedCommit != f.gitCmd("rev-parse", "refs/remotes/fixture/main") {
		t.Fatalf("applied commit lost on cleanup failure: %+v", task)
	}
	if len(f.runs("t2")) != 0 {
		t.Fatal("engine admitted dependent work despite cleanup failure")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed cleanup unexpectedly deleted worktree: %v", err)
	}
}
