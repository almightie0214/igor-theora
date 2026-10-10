package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkMergedFixSync(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	a := seedMergedBoundary(t, f)
	openMergedImplement(t, f, a, true)
	before, old := a.base, a.candidate
	head := moveSyncHead(f, "upstream.txt", "new\n")
	a = restartSync(t, f)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	merged := checkHeadMerge(t, f, a, before, head, old)
	for i := 0; i < 2; i++ {
		a = restartSync(t, f)
		if a.base != head || a.candidate != merged || a.round != 2 || a.entry != "implement" {
			t.Fatalf("synced merged fix rolled back: %+v", a)
		}
		if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
			t.Fatal(err)
		}
		note := readHeadSync(syncEvents(t, f, a.runID))
		if note == nil || note.Outcome != "same" || note.From != head {
			t.Fatalf("repeated stale sync: %+v", note)
		}
	}
	syncRequest(t, f, a)
	a = restartSync(t, f)
	finishMergedSync(t, f, g, a, head, merged)
}

func finishMergedSync(t *testing.T, f *fixture, g *mergedCheck, a *attemptState, head, merged string) {
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) { return submitMergedFix(), nil })
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Diff: "+head+".."+merged)
		gates := runsAt(f.runs("t1"), "gate")
		if len(gates) != 3 || gates[2].CandidateCommit != merged || gates[2].Status != "succeeded" {
			t.Fatal("synced merged fix skipped its Task gate")
		}
		return passReview(), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit != merged || len(g.trees) != 1 {
		t.Fatalf("synced merged fix completion: %+v", out)
	}
}

func checkRoundOneSyncPacket(t *testing.T) {
	t.Parallel()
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
