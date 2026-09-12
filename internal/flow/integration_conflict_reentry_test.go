package flow

import (
	"context"
	"crypto/sha256"
	"reflect"
	"strings"
	"testing"
	"time"
)

func conflictReentryFixture(t *testing.T) (Root, ReenterIntegrationCommand, NodeID) {
	t.Helper()
	r, c := repairFixture(t, ConflictReprepare)
	analysis, err := r.QueryConflictAnalysis(context.Background(), c.Project, c.Notification)
	if err != nil {
		t.Fatal(err)
	}
	release := conflictReleaseCommand(t, r)
	release.ExpectedRevision = c.ExpectedRevision
	if out, err := r.SettleIntegrationReservation(context.Background(), release); err != nil || !out.Released {
		t.Fatal(out, err)
	}
	repair, err := r.ApplyConflictRepair(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "repaired-prepare"})
	if err != nil || claim.Request == nil || claim.Request.Node != repair.Nodes[0] {
		t.Fatal(claim, err)
	}
	return r, parkAndReleasePrepare(t, r, *claim.Request, "prepare-budget"), analysis.Receipt.Node
}

func TestIntegrationConflictReprepareBudgetReentry(t *testing.T) {
	r, c, analysis := conflictReentryFixture(t)
	out, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatalf("accepted conflict reprepare cannot reenter after settled budget park: %v", err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.ReenterIntegration(context.Background(), c)
	if err != nil || !reflect.DeepEqual(out, replay) {
		t.Fatal(replay, err)
	}
	if err := r.Initialize(context.Background(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	assertConflictReentryTopology(t, r, out.Prepare, analysis, 3)
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "reentry-prepare"})
	if err != nil || claim.Request == nil || claim.Request.Node != out.Prepare || claim.Request.Integration.Round != 3 {
		t.Fatal(claim, err)
	}
	// The prerequisite must survive more than one approved budget reentry.
	nextCommand := parkAndReleasePrepare(t, r, *claim.Request, "second-budget")
	second, err := r.ReenterIntegration(context.Background(), nextCommand)
	if err != nil {
		t.Fatal(err)
	}
	finishConflictReentryReview(t, r, second, analysis)
}

func finishConflictReentryReview(t *testing.T, r Root, reentry IntegrationReentryReceipt, analysis NodeID) {
	t.Helper()
	binding := reviewFixtureBinding()
	binding.Candidate = ReviewCandidateReference{Object: "fresh-candidate", Digest: sha256.Sum256([]byte("fresh-candidate"))}
	binding.Head, binding.Commit, binding.Tree = strings.Repeat("d", 40), strings.Repeat("e", 40), strings.Repeat("f", 40)
	binding.Gate = ReviewGateReference{Path: "fresh-gate", Digest: sha256.Sum256([]byte("fresh-gate"))}
	producers := make(map[string]string)
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "fresh-" + string(stage)})
		if err != nil || claim.Request == nil || claim.Request.Integration.Round != 4 {
			t.Fatal(claim, err)
		}
		q := *claim.Request
		for port, run := range producers {
			if q.Inputs[port].ProducerRun != run {
				t.Fatal("stale binding", stage, port, q.Inputs)
			}
		}
		result := freshReentryStageResult(q, stage, binding)
		producers[result.Outputs[0].Port] = q.RunID
		if _, err := r.SettleDevelopment(context.Background(), result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
	assertConflictReentryTopology(t, r, reentry.Prepare, analysis, 4)
}

func assertConflictReentryTopology(t *testing.T, r Root, prepare, analysis NodeID, round uint32) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), "p", "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	var preserved bool
	for _, edge := range b.Tasks[0].Graph.Edges {
		if edge.From == analysis && edge.To == prepare && edge.Kind == RequiresSuccess {
			preserved = true
		}
		if edge.Input == "review" && edge.Kind == Consumes {
			to, _ := developmentBinding(b.Tasks[0].Graph, edge.To)
			from, _ := developmentBinding(b.Tasks[0].Graph, edge.From)
			if to.Round == round && from.Round != round {
				t.Fatal("stale review publication binding", edge)
			}
		}
	}
	if !preserved {
		t.Fatal("authenticated analysis prerequisite discarded")
	}
}

func freshReentryStageResult(q ExecutionRequest, stage DevelopmentStage, binding ReviewBinding) SettleCommand {
	outcome := map[DevelopmentStage]DevelopmentOutcome{DevelopmentPrepare: DevelopmentClean, DevelopmentGate: DevelopmentGatePassed, DevelopmentReview: DevelopmentReviewPassed}[stage]
	result := developmentStageResult(q, stage, outcome, "accepted-fresh-"+string(stage))
	switch stage {
	case DevelopmentPrepare:
		result.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{binding.Candidate})
	case DevelopmentGate:
		result.Outputs[0].Payload = canonicalJSON(ReviewGateEvidence{Binding: binding, Outcome: "pass"})
	case DevelopmentReview:
		result.Outputs[0].Payload = canonicalJSON(ReviewVerdict{Version: 1, Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
		result.ReviewIntegration = reviewIntegrationFixture(q, binding)
	}
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	return result
}
