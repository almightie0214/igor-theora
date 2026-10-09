package engine

import (
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkRoundOneSyncPacket(t *testing.T) {
	f, _ := syncFixture(t)
	seedRestartAttempt(t, f)
	head := moveSyncHead(f, "upstream.txt", "new\n")
	a := restartSync(t, f)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	a = restartSync(t, f)
	if a.base != head || a.round != 1 {
		t.Fatalf("round one sync lost: %+v", a)
	}
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	syncRequest(t, f, a)
	a = restartSync(t, f)
	if a.base != head || a.conversation == nil {
		t.Fatal("synced packet rejected")
	}
}

func checkHeadMerge(t *testing.T, f *fixture, a *attemptState, before, head, old string) string {
	merged := f.gitCmd("-C", a.worktree, "rev-parse", "HEAD")
	if a.base != head || a.candidate != merged || merged == old {
		t.Fatalf("sync state: %+v", a)
	}
	run := runsAt(f.runs("t1"), "implement")
	last := run[len(run)-1]
	if last.BaseCommit != head || last.CandidateCommit != merged {
		t.Fatal("new run metadata is stale")
	}
	requireText(t, a.feedback, "# Restart", shortID(before), shortID(head), shortID(merged), "diff의 기준은 이제")
	note := readHeadSync(syncEvents(t, f, a.runID))
	if note == nil || note.From != before || note.To != head || note.Candidate != merged || note.Outcome != "merged" {
		t.Fatalf("note: %+v", note)
	}
	return merged
}

func checkSyncedCompletion(t *testing.T, f *fixture, g *mergedCheck, a *attemptState, merged string) {
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit != merged || len(g.trees) != 0 {
		t.Fatalf("completion: %+v %+v", out, g.trees)
	}
	captures := runsAt(f.runs("t1"), "capture")
	if !strings.Contains(captures[1].Result, merged) {
		t.Fatal("unchanged submit used stale C")
	}
}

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
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict || !conflictResult(a.result) {
		t.Fatalf("capture did not open round: %v", err)
	}
}
