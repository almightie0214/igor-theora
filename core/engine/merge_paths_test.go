package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2EMergedTreeGateFailureDoesNotAdvanceBranch(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	// Exercise the consuming failure; earlier rounds now continue the attempt.
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("absent", "external.txt"))
	head := ""
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.write("external.txt", "external\n")
		f.gitCmd("add", "external.txt")
		f.gitCmd("commit", "-qm", "Concurrent independent change")
		f.moveMain("HEAD")
		head = f.gitCmd("rev-parse", "HEAD")
		return passReview(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.BlockedReason != "merged_gate_failed" {
		t.Fatalf("wrong merged gate failure: %+v", task)
	}
	if f.gitCmd("rev-parse", "refs/remotes/fixture/main") != head {
		t.Fatal("failed merged tree advanced branch")
	}
	runs := f.runs("t1")
	gates := runsAt(runs, "gate")
	merge := runsAt(runs, "merge")
	if len(gates) != 2 || gates[0].Status != "succeeded" || gates[1].Failure != graph.MergedGateFailed || merge[0].Failure != graph.MergedGateFailed {
		t.Fatalf("gate failures not recorded separately: %+v", runs)
	}
}
func TestE2EDetachedPrimaryUpdatesBranchWithCAS(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.gitCmd("switch", "--detach", f.base)
	// A detached primary stays untouched; only a checked-out main can advance.
	f.gitCmd("worktree", "add", t.TempDir(), "main")
	f.done()
	task := f.task("t1")
	if f.gitCmd("rev-parse", "refs/remotes/fixture/main") != task.MergedCommit || task.MergedCommit == f.base || f.gitCmd("rev-parse", "main") != task.MergedCommit {
		t.Fatalf("branch did not advance: %+v", task)
	}
	if f.gitCmd("rev-parse", "HEAD") != f.base {
		t.Fatal("detached user checkout moved")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "t1.txt")); !os.IsNotExist(err) {
		t.Fatalf("detached checkout was changed: %v", err)
	}
}
func TestE2ECompletedAttemptBecomesDoneDuringCancellation(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	f.tick()
	f.waitJobs()
	if task := f.task("t1"); task.Status != graph.Running {
		t.Fatalf("outcome was collected before cancellation: %+v", task)
	}
	f.cancel()
	if err := f.e.Run(f.ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Run returned %v", err)
	}
	if task := f.task("t1"); task.Status != graph.Done || task.MergedCommit != f.remoteHead() {
		t.Fatalf("completed attempt lost during shutdown: %+v", task)
	}
	if len(f.runs("t2")) != 0 {
		t.Fatal("shutdown admitted dependent task")
	}
}
func TestE2EResetClosesOpenMergeAndGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	path := filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1")
	if err := f.git.AddWorktree(f.ctx, path, "theora/g1/t1/a1", f.base); err != nil {
		t.Fatal(err)
	}
	integration, err := f.git.PrepareIntegration(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(integration, "old-integration.txt")
	if err = os.WriteFile(marker, []byte("discard"), 0600); err != nil {
		t.Fatal(err)
	}
	seedOpenStage(t, f, "merge", path)
	seedOpenStage(t, f, "gate", integration)
	if err = f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	for _, run := range f.runs("t1") {
		if run.Status != "interrupted" || run.Failure != graph.Interrupted {
			t.Errorf("open stage not interrupted: %+v", run)
		}
	}
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 1 {
		t.Fatalf("reset changed attempt: %+v", task)
	}
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("reset left integration contents: %v", err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Errorf("reset removed attempt worktree: %v", err)
	}
	if _, err = os.Stat(integration); err != nil {
		t.Fatalf("integration tree not recreated: %v", err)
	}
}
func seedOpenStage(t *testing.T, f *fixture, stage, tree string) {
	_, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: stage, StartedAt: f.clock.Now(), Worktree: tree, BaseCommit: f.base})
	if err != nil {
		t.Fatal(err)
	}
}
