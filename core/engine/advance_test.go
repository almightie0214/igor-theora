package engine

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EAppliedCommitRemainsDoneAfterUserAdvancesBranch(t *testing.T) {
	t.Parallel()
	for _, checkout := range []string{"checked", "detached"} {
		t.Run(checkout, func(t *testing.T) {
			t.Parallel()
			f := newGitFixture(t, oneTask(), nil)
			if checkout == "detached" {
				f.gitCmd("checkout", "--detach")
				// Application now requires a checkout, even when primary is detached.
				f.gitCmd("worktree", "add", t.TempDir(), "main")
			}
			f.tick()
			f.waitJobs()
			merges := runsAt(f.runs("t1"), "merge")
			if len(merges) != 1 || merges[0].Status != "succeeded" {
				t.Fatalf("expected an applied merge before collection: %+v", merges)
			}
			var result mergeResult
			if err := json.Unmarshal([]byte(merges[0].Result), &result); err != nil {
				t.Fatal(err)
			}
			if f.gitCmd("rev-parse", "refs/remotes/fixture/main") != result.New || f.gitCmd("rev-parse", "main") != result.New {
				t.Fatal("successful merge did not apply its commit")
			}
			// A real user commit arrives after application, before Tick records Done.
			tree := f.gitCmd("rev-parse", "refs/remotes/fixture/main^{tree}")
			next := f.gitCmd("commit-tree", tree, "-p", result.New, "-m", "User work after engine merge")
			f.moveMain(next, result.New)
			f.tick()
			task := f.task("t1")
			if task.Status != graph.Done || task.MergedCommit != result.New || task.Attempt != 1 {
				t.Fatalf("later user advancement invalidated applied commit: %+v", task)
			}
			if f.gitCmd("rev-parse", "refs/remotes/fixture/main") != next {
				t.Fatal("engine overwrote subsequent user work")
			}
			f.gitCmd("merge-base", "--is-ancestor", task.MergedCommit, "refs/remotes/fixture/main")
		})
	}
}
