package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestInheritKeepsWorktreeOnConflict(t *testing.T) {
	// Sequential: The next attempt must inherit the worktree and conflict rounds of the failed attempt.
	t.Parallel()
	f, _ := syncFixture(t)
	f.e.deps.Limits.MaxAttempts = 2
	a, intent := seedCaptureSync(t, f, "before_merge")
	out := spendSyncConflicts(t, f, a, intent)
	checkSyncAbort(t, f, a, intent)
	if err := f.e.transition(f.ctx, a.task, out.event); err != nil {
		t.Fatal(err)
	}
	next := f.e.newAttempt(f.task("t1"), nil)
	if err := f.e.stage(f.ctx, next, "prepare", func() error { return f.e.prepare(f.ctx, next) }); err != nil {
		t.Fatal(err)
	}
	checkSyncInheritance(t, f, next, intent)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 2 {
			requireText(t, req.Items[0].Text, "Inherited worktree:", "base_commit: "+intent.From)
			return submitMergedFix(), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Merge conflict")
		return writeSubmit("base.txt", "combined\n"), nil
	})
	out = f.e.runAttempt(f.ctx, next, false)
	if out.err != nil || out.event.Commit == "" {
		t.Fatalf("inherited completion: %+v", out)
	}
	count := 0
	for _, run := range f.runs("t1") {
		if run.Attempt == 2 && conflictContinue(run) != nil {
			count++
		}
	}
	if count != 1 {
		t.Fatal("first capture did not open fresh conflict round")
	}
	if f.gitCmd("rev-parse", "refs/remotes/fixture/main") != out.event.Commit {
		t.Fatal("not integrated")
	}
}

func spendSyncConflicts(t *testing.T, f *fixture, a *attemptState, intent captureSyncNote) outcome {
	err := f.e.finishCaptureSync(f.ctx, a, intent)
	if failure(err) != graph.MergeConflict {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.e.continueConflictRound(a)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) { return submitMergedFix(), nil })
	for i := 0; i < 2; i++ {
		if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
			t.Fatal(err)
		}
		err = f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
		if i == 0 {
			if failure(err) != graph.ConflictUnresolved {
				t.Fatal(err)
			}
			if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
				t.Fatal(err)
			}
			f.e.continueConflictRound(a)
		}
	}
	if failure(err) != graph.MergeConflict {
		t.Fatalf("cap: %v", err)
	}
	out := f.e.fail(f.ctx, a, err)
	if out.err != nil || out.event.Failure != graph.MergeConflict {
		t.Fatalf("fail: %+v", out)
	}
	return out
}

func checkSyncAbort(t *testing.T, f *fixture, a *attemptState, intent captureSyncNote) {
	captures := runsAt(f.runs("t1"), "capture")
	var value attemptRunResult
	if json.Unmarshal([]byte(captures[len(captures)-1].Result), &value) != nil || value.AfterAbort == nil || value.AfterAbort.Base != intent.From || value.AfterAbort.Candidate != intent.Candidate {
		t.Fatal("after_abort missing old base")
	}
	if f.git.PendingMerge(f.ctx, a.worktree) || f.gitCmd("-C", a.worktree, "rev-parse", "HEAD") != intent.Candidate {
		t.Fatal("abort changed candidate")
	}
}

func checkSyncInheritance(t *testing.T, f *fixture, next *attemptState, intent captureSyncNote) {
	prepares := runsAt(f.runs("t1"), "prepare")
	note := readHeadSync(syncEvents(t, f, prepares[len(prepares)-1].ID))
	if note == nil || note.Outcome != "conflict" || next.base != intent.From || note.To != intent.To {
		t.Fatalf("old base not inherited: %+v %+v", next, note)
	}
	data, err := os.ReadFile(filepath.Join(next.worktree, "base.txt"))
	if err != nil || string(data) != "candidate\n" {
		t.Fatalf("worktree lost: %s %v", data, err)
	}
	if f.gitCmd("-C", next.worktree, "rev-parse", "HEAD") != intent.Candidate {
		t.Fatal("inherit changed HEAD")
	}
}
