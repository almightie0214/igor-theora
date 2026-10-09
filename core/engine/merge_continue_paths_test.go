package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestMergedContinueUsesLastRerun(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	g.failures[1] = goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", "first failure")
	g.failures[2] = goPackageFailure("FAIL\texample.org/project/other\t0.200s\n", "second failure")
	a := seedMergedBoundary(t, f)
	merge, next := mergedFixRecord(t, f)
	gates := runsAt(f.runs("t1"), "gate")
	if next.GateRun != gates[2].ID || len(mergedNotes(t, f, merge)) != 1 {
		t.Fatal("continue did not use last rerun")
	}
	requireText(t, a.mergedTree.Output, "second failure")
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil {
		t.Fatal(f.log.String())
	}
	requireText(t, prior.feedback, "second failure", "# Merged tree")
}

func TestRestartMergeWithoutContinueRedoesMerge(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	a := seedMergeReady(t, f)
	if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
		t.Fatal(err)
	}
	outer := *a
	commit := seedNestedMerge(t, f, a)
	// Process death before gate returns: neither merge nor gate has a result.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil || prior.entry != "merge" || !prior.restartedMerge || prior.base != outer.base || prior.candidate != outer.candidate {
		t.Fatalf("interrupted merge routing: %+v %s", prior, f.log.String())
	}
	if f.gitCmd("-C", outer.worktree, "rev-parse", "HEAD") != outer.candidate || f.gitCmd("rev-parse", "main") == commit {
		t.Fatal("interrupted merge moved worktree or branch")
	}
	g.failures = nil
	f.done()
	if len(g.trees) != 1 || len(runsAt(f.runs("t1"), "merge")) != 2 || len(runsAt(f.runs("t1"), "implement")) != 1 {
		t.Fatal("interrupted merge did not redo 6-1")
	}
}

func seedNestedMerge(t *testing.T, f *fixture, a *attemptState) string {
	path, err := f.git.PrepareIntegration(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	head, err := f.git.Head(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := f.git.Merge(f.ctx, path, head, a.candidate)
	if err != nil {
		t.Fatal(err)
	}
	a.worktree = path
	if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
		t.Fatal(err)
	}
	return commit
}

func TestMergedContinueRejectsUnexpectedTaskHead(t *testing.T) {
	t.Parallel()
	f, _ := newMergedFix(t)
	a := seedMergedBoundary(t, f)
	path := filepath.Join(a.worktree, "extra.txt")
	if err := os.WriteFile(path, []byte("unexpected commit"), 0600); err != nil {
		t.Fatal(err)
	}
	f.gitCmd("-C", a.worktree, "add", "extra.txt")
	f.gitCmd("-C", a.worktree, "commit", "-qm", "Commit outside merged tree")
	head := f.gitCmd("-C", a.worktree, "rev-parse", "HEAD")
	f.e.continueMergedRound(a)
	err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) })
	if failure(err) != graph.InternalError {
		t.Fatalf("unexpected HEAD accepted: %v", err)
	}
	if f.provider.count("t1/implementer") != 1 || f.gitCmd("-C", a.worktree, "rev-parse", "HEAD") != head {
		t.Fatal("invalid HEAD was discarded or sent to provider")
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
}

func TestMergedContinueValidatesNestedGateBeforeBaseChange(t *testing.T) {
	t.Parallel()
	f, _ := newMergedFix(t)
	seedMergedBoundary(t, f)
	runs := f.runs("t1")
	runs[len(runs)-1].BaseCommit = f.gitCmd("rev-parse", "main")
	a := &attemptState{worktree: runs[0].Worktree, round: 1}
	if _, err := f.e.readAttemptRuns(f.ctx, a, runs); err == nil {
		t.Fatal("accepted nested gate with new base rather than merge inputs")
	}
}

func TestNextAttemptInheritsMergedContinueBase(t *testing.T) {
	t.Parallel()
	f, _ := newMergedFix(t)
	f.e.deps.Limits.MaxAttempts = 3
	a := seedMergedBoundary(t, f)
	_, next := mergedFixRecord(t, f)
	if base := latestBase(f.runs("t1"), 1, 0); base != next.Base {
		t.Fatalf("nested gate hid continue base: %s", base)
	}
	f.e.continueMergedRound(a)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.moveMergedTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	err := &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "limit"}
	out := f.e.fail(f.ctx, a, err)
	if out.err != nil {
		t.Fatal(out.err)
	}
	if err := f.e.transition(f.ctx, a.task, out.event); err != nil {
		t.Fatal(err)
	}
	// The next prepare must adopt the tree using H, not the original base.
	task := f.task("t1")
	b := f.e.newAttempt(task, nil)
	if err := f.e.stage(f.ctx, b, "prepare", func() error { return f.e.prepare(f.ctx, b) }); err != nil {
		t.Fatal(err)
	}
	if b.base != next.Base || f.gitCmd("-C", b.worktree, "rev-parse", "HEAD") != next.Candidate || task.Attempt != 2 {
		t.Fatalf("inherit lost merge base: %+v", b)
	}
	prepare := runsAt(f.runs("t1"), "prepare")
	var value struct {
		Inherited struct{ Base, Head string } `json:"inherited"`
	}
	if err := json.Unmarshal([]byte(prepare[1].Result), &value); err != nil {
		t.Fatal(err)
	}
	if value.Inherited.Head != next.Candidate {
		t.Fatal("merged worktree was not inherited")
	}
}

func TestE2EProviderStopInMergedRound(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		checkMergedRequest(t, f, req, n == 1)
		if n == 1 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		return submitMergedFix(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.ReadyStatus })
	before := len(f.runs("t1"))
	f.tick()
	if len(f.runs("t1")) != before {
		t.Error("backoff opened a run")
	}
	f.clock.advance(f.deps.Limits.ProviderBackoffInitial)
	f.done()
	assertMergedFixDone(t, f, g)
}
