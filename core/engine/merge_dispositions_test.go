package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func scriptMergedReviewFix(t *testing.T, f *fixture) agent.Disposition {
	disposition := agent.Disposition{Finding: 1, Action: "rejected", Reason: "Behavior matches the task; only a minor note remains"}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("changed/file.go", "candidate\n"), nil
		case 1:
			requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Findings")
			return unchangedSubmit(disposition), nil
		default:
			last := req.Items[len(req.Items)-1].Text
			if strings.Contains(last, "# Findings") {
				t.Error("merged gate round imposed finding obligations")
			}
			requireText(t, requestText(req), "# Round 3", "# Merged tree")
			return unchangedSubmit(), nil
		}
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		if n != 1 {
			t.Error("unchanged merged round reopened review")
			return passReview(1), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "1. rejected: "+disposition.Reason)
		f.write("external.txt", "new head\n")
		f.commit(nil)
		f.moveMain("HEAD")
		return response(toolCall("submit_review", map[string]any{
			"verdict": "pass", "findings": []agent.Finding{{Severity: "minor", File: "t1.txt", Summary: "Check behavior", Reason: "Nonblocking note"}}, "summary": "Accept implementation with a minor note", "prior": []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "Accept implementation"}},
		})), nil
	})
	return disposition
}

func seedReviewFixMergedBoundary(t *testing.T, f *fixture) *attemptState {
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.rounds(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	if failure(err) != graph.MergedGateFailed {
		t.Fatalf("merge: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestMergedContinueKeepsReviewDispositions(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"live", "merge boundary", "requested", "submitted"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var f *fixture
			var g *mergedCheck
			if mode == "live" {
				f, g = newMergedFix(t)
			} else {
				f, g = newGitMergedFix(t)
			}
			f.e.deps.Limits.MaxFixRounds = 3
			f.deps = f.e.deps
			disposition := scriptMergedReviewFix(t, f)
			var prior *attemptState
			if mode != "live" {
				a := seedReviewFixMergedBoundary(t, f)
				if mode == "requested" {
					openMergedImplement(t, f, a, true)
				}
				if mode == "submitted" {
					f.e.continueMergedRound(a)
					if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
						t.Fatal(err)
					}
				}
				f.e = New(f.deps)
				if err := f.e.Reset(f.ctx); err != nil {
					t.Fatal(err)
				}
				prior = checkMergedReviewRestart(t, f, mode, disposition)
			}
			f.done()
			checkMergedReviewFixDone(t, f, g, mode, disposition)
			if prior != nil {
				checkMergedReviewState(t, prior, disposition)
				if len(prior.submit.Dispositions) != 0 {
					t.Fatal("merged round submit must have empty dispositions")
				}
			}
			if err := checkImplementOrder(f.runs("t1")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkMergedReviewState(t *testing.T, a *attemptState, disposition agent.Disposition) {
	if a == nil {
		t.Fatal("missing merged continuation state")
	}
	if len(a.reviewDispositions) != 1 || a.reviewDispositions[0] != disposition {
		t.Fatalf("finding response lost: %+v", a.reviewDispositions)
	}
	want := agent.Finding{Severity: "minor", File: "t1.txt", Summary: "Check behavior", Reason: "Nonblocking note"}
	if len(a.findings) != 1 || a.findings[0] != want {
		t.Fatalf("accepted review findings lost: %+v", a.findings)
	}
}

func checkMergedReviewRestart(t *testing.T, f *fixture, mode string, disposition agent.Disposition) *attemptState {
	prior := f.e.continued[taskKey{"g1", "t1"}]
	checkMergedReviewState(t, prior, disposition)
	merge, next := mergedFixRecord(t, f)
	if !prior.mergedGateDue || prior.round != 3 || prior.base != next.Base || prior.candidate != next.Candidate {
		t.Fatalf("restart lost merged gate continuation: %+v", prior)
	}
	if prior.mergedTree == nil || prior.mergedTree.Round != 2 || prior.mergedTree.PreviousCandidate != merge.CandidateCommit {
		t.Fatalf("restart lost original reviewed candidate: %+v", prior.mergedTree)
	}
	if prior.entry != "implement" {
		t.Fatalf("restart entry=%s; want implement", prior.entry)
	}
	if (mode == "requested" || mode == "submitted") && prior.continuedFrom != runsAt(f.runs("t1"), "implement")[2].ID {
		t.Fatal("restart lost requested implement connection")
	}
	return prior
}

func checkMergedReviewFixDone(t *testing.T, f *fixture, g *mergedCheck, mode string, disposition agent.Disposition) {
	_, next := mergedFixRecord(t, f)
	if f.task("t1").Attempt != 1 || f.task("t1").MergedCommit != next.Candidate || len(g.trees) != 2 {
		t.Fatal("review fix did not gate and merge M in the same attempt")
	}
	stages := "prepare1 implement1 capture1 gate1 review1 implement2 capture2 review2 merge2 gate2 implement3 "
	if mode == "requested" || mode == "submitted" {
		stages += "implement3 "
	}
	checkRoundStages(t, f, stages+"capture3 merge3 gate3")
	checkDirectCapture(t, f, runsAt(f.runs("t1"), "capture")[2], next.Candidate, true)
	checkMergedReviewRows(t, f, disposition)
	checkMergedReviewGate(t, f, g)
	if mode == "requested" || mode == "submitted" {
		implements := runsAt(f.runs("t1"), "implement")
		var result attemptRunResult
		if err := json.Unmarshal([]byte(implements[3].Result), &result); err != nil {
			t.Fatal(err)
		}
		if result.ContinuedFrom != implements[2].ID {
			t.Fatal("completed implement lost its restart connection")
		}
	}
}

func checkMergedReviewRows(t *testing.T, f *fixture, disposition agent.Disposition) {
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 2 || reviews[0].Round != 1 || reviews[1].Round != 2 || reviews[1].Status != "succeeded" || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("merged round skipped or repeated the original reviews")
	}
	var result agent.Review
	if err := json.Unmarshal([]byte(reviews[1].Result), &result); err != nil {
		t.Fatal(err)
	}
	want := agent.PriorFinding{Finding: 1, Resolved: true, Reason: "Accept implementation"}
	if result.Verdict != "pass" || len(result.Prior) != 1 || result.Prior[0] != want {
		t.Fatalf("round 2 review did not retain the finding resolution: %+v", result)
	}
	wantFinding := agent.Finding{Severity: "minor", File: "t1.txt", Summary: "Check behavior", Reason: "Nonblocking note"}
	if len(result.Findings) != 1 || result.Findings[0] != wantFinding {
		t.Fatalf("round 2 review findings changed: %+v", result.Findings)
	}
	checkMergedSubmitRows(t, f, disposition)
}

func checkMergedSubmitRows(t *testing.T, f *fixture, disposition agent.Disposition) {
	for _, run := range runsAt(f.runs("t1"), "implement") {
		var submit attemptRunResult
		if err := json.Unmarshal(normalizeResult(run.Result), &submit); err != nil {
			t.Fatal(err)
		}
		if run.Round == 2 && (len(submit.Dispositions) != 1 || submit.Dispositions[0] != disposition) {
			t.Fatalf("round 2 finding response lost: %+v", submit.Dispositions)
		}
		if run.Round == 3 && len(submit.Dispositions) != 0 {
			t.Fatal("merged round persisted new finding obligations")
		}
	}
}

func checkMergedReviewGate(t *testing.T, f *fixture, g *mergedCheck) {
	merge, next := mergedFixRecord(t, f)
	runs := f.runs("t1")
	merges, gates := runsAt(runs, "merge"), runsAt(runs, "gate")
	if !succeededCandidate(runs, merge.CandidateCommit) {
		t.Fatal("original reviewed candidate lost its successful gate")
	}
	if gates[1].ID != next.GateRun || gates[2].ID <= merges[1].ID || !integrationGate(gates[2]) || gates[2].Status != "succeeded" {
		t.Fatal("merge did not run a successful nested integration gate")
	}
	if gates[2].BaseCommit != next.Base || gates[2].CandidateCommit != next.Candidate || gates[2].Worktree != g.trees[1] {
		t.Fatal("integration gate consumed the wrong merged tree")
	}
	if g.commits[0] != next.Candidate || g.commits[1] != next.Candidate || merges[1].Status != "succeeded" {
		t.Fatal("failed merged tree was not checked again before merge")
	}
}
