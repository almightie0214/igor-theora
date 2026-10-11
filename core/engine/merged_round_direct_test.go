package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestMergedGateUnchangedRoundGoesToMerge(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		checkMergedRequest(t, f, req, true)
		return submitMergedFix(), nil
	})
	f.done()
	_, next := mergedFixRecord(t, f)
	checkDirectMergedRound(t, f, g, next.Candidate)
	if f.task("t1").MergedCommit != next.Candidate || g.commits[1] != next.Candidate {
		t.Fatal("unchanged head did not gate and merge M")
	}
	if f.provider.count("t1/reviewer") != 1 {
		t.Fatal("unchanged round reopened review")
	}
	checkDirectOrderRejectsBadSkips(t, f.runs("t1"))
}

func TestMergedGateUnchangedRoundAfterHeadMove(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	var head string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		checkMergedRequest(t, f, req, true)
		head = moveDirectHead(f)
		return submitMergedFix(), nil
	})
	f.done()
	_, next := mergedFixRecord(t, f)
	checkDirectMergedRound(t, f, g, next.Candidate)
	merged := f.task("t1").MergedCommit
	if merged == next.Candidate || g.commits[1] != merged || f.gitCmd("rev-parse", merged+"^1") != head || f.gitCmd("rev-parse", merged+"^2") != next.Candidate {
		t.Fatal("merge did not integrate new head with M and gate that tree")
	}
	merges := runsAt(f.runs("t1"), "merge")
	var result mergeResult
	if err := json.Unmarshal([]byte(merges[1].Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.ExpectedOld != head || result.New != merged {
		t.Fatalf("wrong merge inputs: %+v", result)
	}
}

func moveDirectHead(f *fixture) string {
	f.write("external2.txt", "another head\n")
	f.gitCmd("add", "external2.txt")
	f.gitCmd("commit", "-qm", "Advance during merged round")
	f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
	return f.gitCmd("rev-parse", "HEAD")
}

func checkDirectMergedRound(t *testing.T, f *fixture, g *mergedCheck, candidate string) {
	runs := f.runs("t1")
	checkRoundStages(t, f, "prepare1 implement1 capture1 gate1 review1 merge1 gate1 implement2 capture2 merge2 gate2")
	capture := runsAt(runs, "capture")[1]
	checkDirectCapture(t, f, capture, candidate, true)
	if len(g.commits) != 2 || g.commits[0] != candidate || f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
		t.Fatalf("wrong gate count or completion: commits=%v task=%+v", g.commits, f.task("t1"))
	}
	gates := runsAt(runs, "gate")
	if !integrationGate(gates[2]) || gates[2].Status != "succeeded" || gates[2].CandidateCommit != candidate {
		t.Fatalf("round 2 did not run integration gate: %+v", gates[2])
	}
	if err := checkImplementOrder(runs); err != nil {
		t.Fatal(err)
	}
}

func checkDirectCapture(t *testing.T, f *fixture, capture store.Run, candidate string, skipped bool) {
	var result struct {
		Candidate string `json:"candidate_commit"`
		Unchanged bool   `json:"unchanged"`
		Skipped   string `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(capture.Result), &result); err != nil {
		t.Fatal(err)
	}
	want := ""
	if skipped {
		want = "gate_review_unchanged_after_merged_gate"
	}
	if capture.Status != "succeeded" || capture.CandidateCommit != candidate || result.Candidate != candidate || !result.Unchanged || result.Skipped != want {
		t.Fatalf("wrong unchanged capture: %+v %+v", capture, result)
	}
	events, err := f.db.Events(f.ctx, capture.ID)
	if err != nil {
		t.Fatal(err)
	}
	if readCaptureSync(events) != nil || strings.Contains(capture.Result, "synced") {
		t.Fatal("unchanged merged round performed capture sync")
	}
}

func TestMergedGateChangedRoundRunsGateAndReview(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	var head string
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		head = moveDirectHead(f)
		return writeSubmit("changed/file.go", "fixed\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("external.txt", "new head\n")
			f.gitCmd("add", "external.txt")
			f.gitCmd("commit", "-qm", "Advance before merge")
			f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		} else {
			requireText(t, req.Items[0].Text, "base_commit: "+head, "Diff: "+head+"..")
		}
		return passReview(), nil
	})
	f.done()
	checkRoundStages(t, f, "prepare1 implement1 capture1 gate1 review1 merge1 gate1 implement2 capture2 gate2 review2 merge2")
	_, next := mergedFixRecord(t, f)
	capture := runsAt(f.runs("t1"), "capture")[1]
	var result struct {
		Synced    *syncedTree `json:"synced"`
		Unchanged bool        `json:"unchanged"`
		Skipped   string      `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(capture.Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.Synced == nil || result.Synced.Base != head || result.Synced.Candidate == next.Candidate || result.Unchanged || result.Skipped != "" || len(g.commits) != 1 {
		t.Fatalf("changed round bypassed ordinary capture/gate/review: %+v", result)
	}
	gates := runsAt(f.runs("t1"), "gate")
	reviews := runsAt(f.runs("t1"), "review")
	if integrationGate(gates[2]) || gates[2].CandidateCommit != result.Synced.Candidate || reviews[1].CandidateCommit != result.Synced.Candidate || f.task("t1").MergedCommit != result.Synced.Candidate {
		t.Fatal("gate, review and merge did not consume changed and synced candidate")
	}
}

func TestMergedGateUnchangedRoundWithoutPassedGateRunsGate(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	seedMergedBoundary(t, f)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil || !prior.mergedGateDue {
		t.Fatalf("restart lost merged gate obligation: %+v", prior)
	}
	// Remove the original candidate's successful gate after reset has consumed
	// the stage history. The skip decision must read the durable rows afresh.
	execGoal(t, f, "DELETE FROM runs WHERE id=?", runsAt(f.runs("t1"), "gate")[0].ID)
	if passed, err := f.e.mergedCandidatePassed(f.ctx, prior); err != nil || passed {
		t.Fatalf("missing original gate counted as passed: %v %v", passed, err)
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return submitMergedFix(), nil
	})
	f.done()
	checkRoundStages(t, f, "prepare1 implement1 capture1 review1 merge1 gate1 implement2 capture2 gate2 review2 merge2")
	_, next := mergedFixRecord(t, f)
	checkDirectCapture(t, f, runsAt(f.runs("t1"), "capture")[1], next.Candidate, false)
	gates := runsAt(f.runs("t1"), "gate")
	if len(g.commits) != 1 || integrationGate(gates[1]) || gates[1].CandidateCommit != next.Candidate || gates[1].Status != "succeeded" || f.task("t1").MergedCommit != next.Candidate {
		t.Fatal("missing original gate did not force candidate gate and review")
	}
}

func TestMergedGateUnchangedRoundFailureUsesRoundCap(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	g.failures[2] = g.failures[1]
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		return submitMergedFix(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	_, next := mergedFixRecord(t, f)
	checkDirectCapture(t, f, runsAt(f.runs("t1"), "capture")[1], next.Candidate, true)
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 2 || merges[1].Round != 2 || merges[1].Failure != graph.MergedGateFailed || mergeContinue(merges[1]) != nil || len(g.commits) != 2 || len(runsAt(f.runs("t1"), "review")) != 1 || f.task("t1").Attempt != 1 {
		t.Fatal("unchanged merged round did not consume a fix round at the cap")
	}
}

func checkDirectOrderRejectsBadSkips(t *testing.T, runs []store.Run) {
	for _, mode := range []string{"marker", "unchanged", "original gate", "continue"} {
		t.Run(mode, func(t *testing.T) {
			copy := append([]store.Run(nil), runs...)
			for i := range copy {
				run := &copy[i]
				switch {
				case mode == "marker" && run.Stage == "capture" && run.Round == 2:
					run.Result = strings.ReplaceAll(run.Result, "gate_review_unchanged_after_merged_gate", "other")
				case mode == "unchanged" && run.Stage == "capture" && run.Round == 2:
					run.Result = strings.ReplaceAll(run.Result, `"unchanged":true`, `"unchanged":false`)
				case mode == "original gate" && run.Stage == "gate" && !integrationGate(*run):
					run.CandidateCommit = strings.Repeat("a", 40)
				case mode == "continue" && run.Stage == "merge" && run.Round == 1:
					run.Result = "{}"
				}
			}
			if err := checkImplementOrder(copy); err == nil {
				t.Fatal("invalid merge skip accepted")
			}
		})
	}
}

func TestMergedGateRestartAfterSkippedCapture(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"capture", "merge"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			f, g := newMergedFix(t)
			a := seedMergedBoundary(t, f)
			f.e.continueMergedRound(a)
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return submitMergedFix(), nil
			})
			if err := f.e.roundStages(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			checkDirectCapture(t, f, runsAt(f.runs("t1"), "capture")[1], a.candidate, true)
			if stage == "merge" {
				if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
					t.Fatal(err)
				}
			}
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			prior := f.e.continued[taskKey{"g1", "t1"}]
			if prior == nil || !prior.mergedGateDue {
				t.Fatalf("skip capture could not restart: %+v %s", prior, f.log.String())
			}
			f.done()
			checkDirectRestartRows(t, f, a.candidate, true)
			if len(g.commits) != 2 || g.commits[1] != a.candidate || len(runsAt(f.runs("t1"), "review")) != 1 || prior.mergedGateDue || f.task("t1").MergedCommit != a.candidate {
				t.Fatal("restart did not gate M without candidate gate and review, then clear due")
			}
		})
	}
}

// Inspect durable rows, not just the restored in-memory obligation or gate calls.
func checkDirectRestartRows(t *testing.T, f *fixture, candidate string, integrated bool) {
	runs := f.runs("t1")
	if err := checkImplementOrder(runs); err != nil {
		t.Fatalf("restarted run history is invalid: %v", err)
	}
	gates := runsAt(runs, "gate")
	if len(gates) != 3 {
		t.Fatalf("restart persisted an unexpected gate count: %+v", gates)
	}
	last := gates[2]
	if integrationGate(last) != integrated || last.Round != 2 || last.Status != "succeeded" || last.CandidateCommit != candidate {
		t.Fatalf("restart persisted the wrong gate for round 2: %+v", last)
	}
}

func TestMergedGateChangedRoundRestartBeforeMerge(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	a := seedMergedBoundary(t, f)
	f.e.continueMergedRound(a)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("changed/file.go", "fixed\n"), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return passReview(), nil
	})
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil || prior.mergedGateDue || prior.entry != "merge" {
		t.Fatalf("restart reintroduced checked tree gate obligation: %+v %s", prior, f.log.String())
	}
	f.done()
	checkRoundStages(t, f, "prepare1 implement1 capture1 gate1 review1 merge1 gate1 implement2 capture2 gate2 review2 merge2 merge2")
	checkDirectRestartRows(t, f, a.candidate, false)
	if len(g.commits) != 1 || f.task("t1").MergedCommit != a.candidate {
		t.Fatal("changed round restart added a redundant merged gate")
	}
}
