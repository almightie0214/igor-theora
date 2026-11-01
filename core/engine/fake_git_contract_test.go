package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assertUnchangedHead(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "capture") {
		if run.Attempt == 2 && strings.Contains(run.Result, `"unchanged":true`) && strings.Contains(run.Result, `"candidate_commit":"`) {
			return
		}
	}
	t.Fatal("unchanged inherited head was not the candidate")
}

func checkTaskMissingTree(t *testing.T, owner bool) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	designOK(t, f.e.implement(f.ctx, a))
	designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
	path, branch := a.worktree, a.branch
	head := f.branchHead(branch)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if !owner {
		if err := os.Remove(path + ".owner"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.e.restartAttempt(f.ctx, a.task); err == nil || failure(err) != graph.InternalError {
		t.Fatal("missing tree accepted", err)
	}
	if f.branchHead(branch) != head {
		t.Fatal("missing tree changed task ref", f.task("t1"))
	}
	if _, err := os.Stat(path + ".owner"); owner && err != nil {
		t.Fatal("missing tree owner removed", err)
	}
	assertTaskGitChangedNote(t, f)
}

func checkFailedHeadSyncInherit(t *testing.T, attempt int) {
	f, a := headSyncStart(t)

	target := moveSyncHead(f, "upstream.txt", "upstream\n")
	a.syncHead = true
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "kept\n"})), nil
		}
		return response(codex.Item{Kind: "message", Role: "assistant", Text: "No submission."}), nil
	})
	err := f.e.implement(f.ctx, a)
	if err == nil {
		t.Fatal("expected no submission")
	}
	merged := f.treeHead(a.worktree)
	designOK(t, f.e.abortConflict(f.ctx, a))
	patch, salvageErr := f.e.salvage(f.ctx, a)
	designOK(t, salvageErr)
	designOK(t, f.e.closeStage(f.ctx, a, err, patch))
	task := a.task
	task.Attempt = attempt
	next := f.e.newAttempt(task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok || next.base != target {
		t.Fatal("synced tree not inherited", ok, err, next.base, target)
	}
	data, err := os.ReadFile(filepath.Join(next.worktree, "t1.txt"))
	if err != nil || string(data) != "kept\n" {
		t.Fatal("model edit lost", string(data), err)
	}
	parents, err := f.git.CommitParents(f.ctx, f.treeHead(next.worktree))
	if err != nil || len(parents) != 1 || parents[0] != merged {
		t.Fatal("carry parent changed", parents, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("synced source marked changed", bad, err)
	}
}

type stopFailureAbortGit struct {
	Git
	after bool
}

func (g stopFailureAbortGit) Bind(ctx context.Context, branch string) (Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	if err != nil {
		return nil, err
	}
	return stopFailureAbortGit{Git: bound, after: g.after}, nil
}

func (g stopFailureAbortGit) AbortMerge(ctx context.Context, path string) error {
	if g.after {
		if err := g.Git.AbortMerge(ctx, path); err != nil {
			return err
		}
	}
	return context.Canceled
}

func checkHeadSyncPriorAbortInherit(t *testing.T) {
	f, a, source := conflictPrepareSource(t, "after_abort")
	f.write("base.txt", "candidate\n")
	target := moveSyncHead(f, "upstream.txt", "new\n")
	ok, err := f.e.adoptInPlace(f.ctx, a, f.git, f.runs("t1"), source)
	if err != nil || !ok || a.base != target {
		t.Fatal("prepare sync after abort", ok, err, a.base, target)
	}
	merged := f.treeHead(a.worktree)
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err = f.e.adoptTree(f.ctx, next)
	if err != nil || !ok || next.base != target {
		t.Fatal("older abort overrode sync", ok, err, next.base, target)
	}
	parents, err := f.git.CommitParents(f.ctx, f.treeHead(next.worktree))
	if err != nil || len(parents) != 1 || parents[0] != merged {
		t.Fatal("synced head not carried", parents, err)
	}
}

func failureAbortFixture(t *testing.T, phase string) (*fixture, *attemptState) {
	f, _ := newConflictFixture(t)

	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Git = stopFailureAbortGit{Git: f.git, after: phase != "before"}
	out := f.e.fail(f.ctx, a, &agent.RunError{Failure: string(graph.NoSubmit)})
	if !errors.Is(out.err, context.Canceled) {
		t.Fatal("failure abort did not interrupt", out.err)
	}
	f.e.deps.Git = f.git
	if phase == "changed" {
		changeTaskGit(t, f, a.worktree, "merge")
	}
	a.afterAbort, a.result = nil, nil
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	return f, a
}

func checkFailureAbortRestart(t *testing.T, phase string) {
	f, a := failureAbortFixture(t, phase)
	head, branch := f.treeHead(a.worktree), f.branchHead(a.branch)
	file, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil {
		t.Fatal(err)
	}
	aborts, captures, pushes := len(f.calls("AbortMerge")), len(f.calls("Capture")), len(f.calls("PushCommit"))
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if phase == "changed" {
		if err == nil || restarted != nil {
			t.Fatal("changed abort accepted", err)
		}
		checkFailureAbortUnchanged(t, f, a, head, branch, file, []int{aborts, captures, pushes})
		return
	}
	if err != nil || restarted == nil || restarted.gitExpected == nil {
		t.Fatal("normal abort restart", err)
	}
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok {
		t.Fatal("normal abort not inherited", ok, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("normal abort marked changed", bad, err)
	}
}

func checkFailureAbortUnchanged(t *testing.T, f *fixture, a *attemptState, head, branch string, file []byte, counts []int) {
	after, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil || string(after) != string(file) || f.treeHead(a.worktree) != head || f.branchHead(a.branch) != branch {
		t.Fatal("changed abort tree modified", err)
	}
	for i, method := range []string{"AbortMerge", "Capture", "PushCommit"} {
		if len(f.calls(method)) != counts[i] {
			t.Fatal("changed abort used", method)
		}
	}
}

func captureAbortFixture(t *testing.T, kind string) (*fixture, *attemptState, error) {
	f, _ := newConflictFixture(t)

	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if kind == "sync" {
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			moveSyncHead(f, "base.txt", "second upstream\n")
			return writeSubmit("base.txt", "first resolution\n"), nil
		})
		if err := f.e.implement(f.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	want := graph.ConflictUnresolved
	if kind == "sync" {
		want = graph.MergeConflict
	}
	if failure(err) != want {
		t.Fatal("second conflict", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	a = mustRestartConflict(t, f, a.task)
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if kind == "sync" {
			moveSyncHead(f, "base.txt", "new upstream\n")
			return writeSubmit("base.txt", "resolved\n"), nil
		}
		return response(laneTerminal("submit")), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err = f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict || !f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatal("third conflict", err)
	}
	return f, a, err
}

func checkCaptureAbort(t *testing.T, kind, phase string, run bool) {
	f, a, cause := captureAbortFixture(t, kind)
	if phase != "finished" {
		f.e.deps.Git = stopFailureAbortGit{Git: f.git, after: phase != "before" && !strings.HasPrefix(phase, "repeat")}
	}
	if phase == "finished" {
		designOK(t, f.e.abortConflict(f.ctx, a))
		patch, err := f.e.salvage(f.ctx, a)
		designOK(t, err)
		designOK(t, f.e.closeStage(f.ctx, a, cause, patch))
		if f.git.PendingMerge(f.ctx, a.worktree) {
			t.Fatal("conflict failure not finalized")
		}
		bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
		if err != nil || len(bad) != 0 {
			t.Fatal("normal conflict marked changed", bad, err)
		}
		next := f.e.newAttempt(a.task, nil)
		if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
			t.Fatal(err)
		}
		if ok, err := f.e.adoptTree(f.ctx, next); err != nil || !ok {
			t.Fatal("finished abort not inherited", ok, err)
		}
		return
	}
	out := f.e.fail(f.ctx, a, cause)
	if !errors.Is(out.err, context.Canceled) {
		t.Fatal("abort not interrupted", out.err)
	}
	checkCaptureAbortRestart(t, f, a, phase, run)
}

func checkCaptureAbortRestart(t *testing.T, f *fixture, a *attemptState, phase string, run bool) {
	f.e.deps.Git = f.git
	if kind := map[string]string{"changed": "merge", "head": "head"}[phase]; kind != "" {
		changeTaskGit(t, f, a.worktree, kind)
	}
	head, branch, counts := f.treeHead(a.worktree), f.branchHead(a.branch), []int{len(f.calls("AbortMerge")), len(f.calls("Capture")), len(f.calls("PushCommit"))}
	file, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil {
		t.Fatal(err)
	}
	a.result, a.afterAbort = nil, nil
	designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if phase == "changed" || phase == "head" {
		if err == nil || restarted != nil {
			t.Fatal("changed capture abort accepted", restarted, err)
		}
		checkFailureAbortUnchanged(t, f, a, head, branch, file, counts)
		assertTaskGitChangedNote(t, f)
		return
	}
	if err != nil || restarted == nil {
		t.Fatal("capture abort restart", restarted, err)
	}
	if strings.HasPrefix(phase, "repeat") {
		repeatCaptureAbort(t, f, restarted, phase, run)
		return
	}
	if strings.HasPrefix(phase, "prepare") {
		interruptedAbortPrepare(t, f, a, phase)
	}
	checkCaptureAbortContinuation(t, f, a, restarted, run)
}

func checkCaptureAbortContinuation(t *testing.T, f *fixture, a, restarted *attemptState, run bool) {
	if run {
		err := f.e.runAttemptStages(f.ctx, restarted, false)
		if failure(err) != graph.MergeConflict {
			t.Fatal("capture did not finish conflict failure", err)
		}
		designOK(t, f.e.abortConflict(f.ctx, restarted))
		patch, salvageErr := f.e.salvage(f.ctx, restarted)
		designOK(t, salvageErr)
		designOK(t, f.e.closeStage(f.ctx, restarted, err, patch))
		return
	}
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok {
		t.Fatal("capture abort not inherited", ok, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("normal abort marked changed", bad, err)
	}
}
