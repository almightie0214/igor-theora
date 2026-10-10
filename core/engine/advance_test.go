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
			f := newFixture(t, oneTask(), nil)
			if checkout == "detached" {
				f.gitCmd("checkout", "--detach")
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
			if f.gitCmd("rev-parse", "refs/heads/goal/g1") != result.New || f.gitCmd("rev-parse", "main") == result.New {
				t.Fatal("successful merge did not apply its commit")
			}
			// A real user commit arrives after application, before Tick records Done.
			tree := f.gitCmd("rev-parse", "refs/heads/goal/g1^{tree}")
			next := f.gitCmd("commit-tree", tree, "-p", result.New, "-m", "User work after engine merge")
			f.gitCmd("update-ref", "refs/heads/goal/g1", next, result.New)
			f.tick()
			task := f.task("t1")
			if task.Status != graph.Done || task.MergedCommit != result.New || task.Attempt != 1 {
				t.Fatalf("later user advancement invalidated applied commit: %+v", task)
			}
			if f.gitCmd("rev-parse", "refs/heads/goal/g1") != next {
				t.Fatal("engine overwrote subsequent user work")
			}
			f.gitCmd("merge-base", "--is-ancestor", task.MergedCommit, "refs/heads/goal/g1")
		})
	}
}
