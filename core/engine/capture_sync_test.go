package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCaptureSyncSkipsMergedGate(t *testing.T) {
	t.Parallel()
	f, g := syncFixture(t)
	var head string
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		head = moveSyncHead(f, "upstream.txt", "new\n")
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		captures := runsAt(f.runs("t1"), "capture")
		var value attemptRunResult
		if len(captures) != 1 || json.Unmarshal([]byte(captures[0].Result), &value) != nil || value.Synced == nil || value.Synced.Base != head {
			t.Fatalf("no synced result: %+v", captures)
		}
		requireText(t, req.Items[0].Text, "Diff: "+head+".."+value.Synced.Candidate)
		gates := runsAt(f.runs("t1"), "gate")
		if len(gates) != 1 || gates[0].CandidateCommit != value.Synced.Candidate || gates[0].Status != "succeeded" {
			t.Fatal("final tree not gated")
		}
		return passReview(), nil
	})
	f.done()
	if len(g.trees) != 0 {
		t.Fatal("merge tree gate opened")
	}
	run := runsAt(f.runs("t1"), "capture")[0]
	intent := readCaptureSync(syncEvents(t, f, run.ID))
	if intent == nil || intent.From != run.BaseCommit || intent.To != head || intent.Candidate == f.task("t1").MergedCommit {
		t.Fatalf("intent: %+v", intent)
	}
	if parents := f.gitCmd("show", "-s", "--format=%P", f.task("t1").MergedCommit); parents != intent.Candidate+" "+head {
		t.Fatal(parents)
	}
}

func TestCaptureSyncConflictOpensRound(t *testing.T) {
	t.Parallel()
	t.Run("ordinary", checkCaptureConflict)
	t.Run("unchanged_fix_before_replacement_note", checkUnchangedCaptureSync)
	t.Run("staged", checkStagedCaptureSync)
	for _, point := range []string{"before_note", "before_merge", "conflict", "clean"} {
		t.Run(point, func(t *testing.T) { t.Parallel(); checkCaptureSyncBoundary(t, point) })
	}
	for _, point := range []string{"before_request", "after_request"} {
		t.Run("second_"+point, func(t *testing.T) { t.Parallel(); checkCaptureRoundRestart(t, point) })
	}
}

// A staged resolution is still a pending merge, not the removed budget exception.
func checkStagedCaptureSync(t *testing.T) {
	t.Parallel()
	f, _ := syncFixture(t)
	_, intent := seedCaptureSync(t, f, "staged")
	a := interruptCaptureBeforeNote(t, f, restartSync(t, f), intent)
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict {
		t.Fatal("pending merge bypassed conflict round", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	captures := runsAt(f.runs("t1"), "capture")
	run := captures[len(captures)-1]
	next := conflictContinue(run)
	if next == nil || next.PreviousCandidate != intent.Candidate || next.PreviousBase != intent.From || next.Base != intent.To || len(next.Files) != 0 {
		t.Fatal("staged pending merge lost continuation", run)
	}
	if f.treeHead(a.worktree) != intent.Candidate || !f.git.PendingMerge(f.ctx, a.worktree) || len(runsAt(f.runs("t1"), "gate")) != 0 || len(runsAt(f.runs("t1"), "review")) != 0 {
		t.Fatal("pending merge committed or gated before implement")
	}
	finishStagedCaptureRound(t, f, intent)
}

func finishStagedCaptureRound(t *testing.T, f *fixture, intent captureSyncNote) {
	a := restartSync(t, f)
	if a.round != 2 || a.base != intent.To || a.entry != "implement" {
		t.Fatal("staged pending merge did not open round 2", a)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, itemsText(req.Items), "# Round 2", "# Merge conflict")
		return writeSubmit("base.txt", "combined\n"), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit == "" || f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatal("conflict round did not finish staged merge", out)
	}
	parents, err := f.git.CommitParents(f.ctx, out.event.Commit)
	if err != nil || len(parents) != 2 || parents[0] != intent.Candidate || parents[1] != intent.To {
		t.Fatal("lost merge parents", parents, err)
	}
}

func checkUnchangedCaptureSync(t *testing.T) {
	t.Parallel()
	f, _ := syncFixture(t)
	a := seedSyncReviewFix(t, f)
	a.result = a.submit
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	head := moveSyncHead(f, "t1.txt", "upstream\n")
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	intent := captureSyncNote{From: a.base, To: head, Candidate: a.candidate}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"capture_sync": intent}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.git.MergeHead(f.ctx, a.worktree, head); err != nil {
		t.Fatal(err)
	}
	a = interruptCaptureBeforeNote(t, f, restartSync(t, f), intent)
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict {
		t.Fatalf("wrong conflict failure: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	captures := runsAt(f.runs("t1"), "capture")
	checkDurableCapture(t, captures[len(captures)-1], intent, false)
	next := conflictContinue(captures[len(captures)-1])
	if len(next.Commits) == 0 {
		t.Fatal("capture conflict missing upstream commits")
	}
	a = restartSync(t, f)
	if a.round != 3 || a.base != head {
		t.Fatalf("wrong conflict round: %+v", a)
	}
	requireText(t, a.feedback, "# Round 3", "# Merge conflict")
	if err := checkImplementOrder(f.runs("t1")); err != nil {
		t.Fatal(err)
	}
}

func checkCaptureConflict(t *testing.T) {
	t.Parallel()
	f, g := syncFixture(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			moveSyncHead(f, "base.txt", "upstream\n")
			return writeSubmit("base.txt", "candidate\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Merge conflict")
		captures := runsAt(f.runs("t1"), "capture")
		run, next := conflictRecord(t, f)
		intent := readCaptureSync(syncEvents(t, f, run.ID))
		if len(captures) != 1 || run.Stage != "capture" || intent == nil || intent.Candidate != next.PreviousCandidate || intent.From != next.PreviousBase || intent.To != next.Base {
			t.Fatalf("capture conflict: %+v %+v", run, intent)
		}
		if len(runsAt(f.runs("t1"), "gate")) != 0 || len(runsAt(f.runs("t1"), "review")) != 0 {
			t.Fatal("conflicting candidate reached gate/review")
		}
		return writeSubmit("base.txt", "combined\n"), nil
	})
	f.done()
	if f.task("t1").Attempt != 1 || len(g.trees) != 0 {
		t.Fatal("conflict consumed attempt or merged gate")
	}
	if err := checkImplementOrder(f.runs("t1")); err != nil {
		t.Fatal(err)
	}
}

func seedCaptureSync(t *testing.T, f *fixture, point string) (*attemptState, captureSyncNote) {
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "candidate\n"), nil
	})
	a := seedSubmittedAttempt(t, f)
	if err := os.WriteFile(filepath.Join(a.worktree, "base.txt"), []byte("candidate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := "base.txt"
	if point == "clean" {
		path = "upstream.txt"
	}
	head := moveSyncHead(f, path, "upstream\n")
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	note := captureSyncNote{From: a.base, To: head, Candidate: a.candidate}
	if point == "before_note" {
		return a, note
	}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"capture_sync": note}); err != nil {
		t.Fatal(err)
	}
	if point != "before_merge" {
		if _, err := f.git.MergeHead(f.ctx, a.worktree, head); err != nil {
			t.Fatal(err)
		}
	}
	if point == "staged" {
		if err := os.WriteFile(filepath.Join(a.worktree, "base.txt"), []byte("combined\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.git.StageFiles(f.ctx, a.worktree); err != nil {
			t.Fatal(err)
		}
		if files, err := f.git.ConflictFiles(f.ctx, a.worktree); err != nil || len(files) != 0 || !f.git.PendingMerge(f.ctx, a.worktree) {
			t.Fatal("expected staged pending merge", files, err)
		}
	}
	return a, note
}

func checkCaptureSyncBoundary(t *testing.T, point string) {
	f, g := syncFixture(t)
	_, intent := seedCaptureSync(t, f, point)
	a := restartSync(t, f)
	if point != "before_note" {
		if a.captureSync == nil || *a.captureSync != intent {
			t.Fatalf("intent not selected: %+v", a)
		}
		a = interruptCaptureBeforeNote(t, f, a, intent)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[len(req.Items)-1].Text, "# Merge conflict")
		return writeSubmit("base.txt", "combined\n"), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit == "" || len(g.trees) != 0 {
		t.Fatalf("boundary completion: %+v %+v", out, g.trees)
	}
	checkCaptureRows(t, f, intent, point == "clean")
}

func checkCaptureRows(t *testing.T, f *fixture, intent captureSyncNote, clean bool) {
	captures := runsAt(f.runs("t1"), "capture")
	var durable *store.Run
	for i := range captures {
		if captures[i].Status != "interrupted" {
			durable = &captures[i]
			break
		}
	}
	if durable == nil {
		t.Fatal("replacement capture has no durable result")
	}
	checkDurableCapture(t, *durable, intent, clean)
	if err := checkImplementOrder(f.runs("t1")); err != nil {
		t.Fatal(err)
	}
	if gates := runsAt(f.runs("t1"), "gate"); len(gates) != 1 || gates[0].BaseCommit != intent.To {
		t.Fatal("final tree gate missing")
	}
}

func checkCaptureRoundRestart(t *testing.T, point string) {
	f, _ := syncFixture(t)
	_, intent := seedCaptureSync(t, f, "conflict")
	a := restartSync(t, f)
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	a = restartSync(t, f)
	if a.round != 2 || a.entry != "implement" {
		t.Fatalf("no round: %+v", a)
	}
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.moveConflictTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if point == "after_request" {
		syncRequest(t, f, a)
	}
	a = restartSync(t, f)
	checkSecondConflictRestart(t, f, a, intent.To, point)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "combined\n"), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit == "" {
		t.Fatalf("second restart completion: %+v", out)
	}
	checkCaptureRows(t, f, intent, false)
}
