package engine

import (
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
)

func checkUntouchedSync(t *testing.T, note *headSyncNote, state, base, first, before, after string) {
	if note == nil || note.Outcome != state || base != first || before != after {
		t.Fatalf("worktree changed: %+v %q", note, after)
	}
}

func checkDelayedConflict(t *testing.T, f *fixture, a *attemptState) {
	if f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatal("restart left merge")
	}
	a.submit = &agent.Submit{Summary: "keep"}
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.submitNotice(f.ctx, a, *a.submit); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict || !conflictResult(a.result) {
		t.Fatalf("capture did not open round: %v", err)
	}
}
