package flow

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationReadinessReceiptFailureRollsBackLeaf(t *testing.T) {
	r, c := integrationReadinessFixture(t, 3, reviewFixtureBinding())
	ctx := context.Background()
	// Fault injection only: lifecycle activation still uses the owner command.
	if _, err := r.store.db.Exec(`CREATE TRIGGER readiness_fail BEFORE INSERT ON flow_receipts WHEN NEW.command_id='ready-publish' BEGIN SELECT RAISE(ABORT,'receipt failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadyIntegration(ctx, c); err == nil {
		t.Fatal("receipt fault ignored")
	}
	assertIntegrationReadinessParked(t, r)
	if _, err := r.store.db.Exec("DROP TRIGGER readiness_fail"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadyIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationReadinessMissingPinnedTargetStaysParked(t *testing.T) {
	r, result := developmentSettlementFixture(t)
	result.Outcome = string(DevelopmentReviewPassed)
	setReviewFixtureVerdict(&result)
	if _, err := r.SettleDevelopment(context.Background(), result, developmentApplication(t, r, result)); err != nil {
		t.Fatal(err)
	}
	b, err := r.QueryBundle(context.Background(), result.Project, "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	c := ReadyIntegrationCommand{Project: result.Project, Goal: b.ID, Task: b.Tasks[0].ID, Node: NodeID(DevelopmentPublish), CommandID: "unpin", ExpectedRevision: b.Tasks[0].Graph.Revision, Reservation: "invented", Candidate: IntegrationCandidateEvidence{Binding: reviewFixtureBinding()}}
	if _, err := r.ReadyIntegration(context.Background(), c); err == nil {
		t.Fatal("unpinned target opened")
	}
	s, err := r.QueryRuntime(context.Background(), result.Project, b.ID)
	if err != nil || s.Tasks[c.Task] != TaskParked {
		t.Fatal(s, err)
	}
}

func TestIntegrationReadinessDoesNotBypassPause(t *testing.T) {
	r, c := integrationReadinessFixture(t, 3, reviewFixtureBinding())
	ctx := context.Background()
	limits := ExecutionLimits{Concurrency: 1024}
	caller := ExecutionPolicyCaller{Project: c.Project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture", CrewCeiling: limits, ProjectCeiling: limits}
	pause := SetExecutionPausedCommand{Project: c.Project, CommandID: "pause", ExpectedScopeRevision: 1, Paused: true, Reason: "operator pause"}
	if _, err := r.SetExecutionPaused(ctx, caller, pause); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadyIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "paused-publish"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_paused" {
		t.Fatal(claim, err)
	}
	pause.CommandID, pause.ExpectedRevision, pause.Paused = "resume", 1, false
	if _, err := r.SetExecutionPaused(ctx, caller, pause); err != nil {
		t.Fatal(err)
	}
	claim, err = r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "resumed-publish"})
	if err != nil || claim.Request == nil || claim.Request.Node != c.Node {
		t.Fatal(claim, err)
	}
}

func settleReadinessReprepareRound(t *testing.T, r Root, binding ReviewBinding) string {
	t.Helper()
	ctx := context.Background()
	var prepareRun string
	for i, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "round2-" + string(stage)})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		q := *claim.Request
		outcomes := []DevelopmentOutcome{DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
		result := developmentStageResult(q, stage, outcomes[i], "round2-result-"+string(stage))
		switch stage {
		case DevelopmentPrepare:
			prepareRun = q.RunID
			setRoundPayload(t, &result, struct{ Candidate ReviewCandidateReference }{binding.Candidate})
		case DevelopmentGate:
			setRoundPayload(t, &result, ReviewGateEvidence{Binding: binding, Outcome: "pass"})
		case DevelopmentReview:
			setRoundPayload(t, &result, ReviewVerdict{Version: 1, Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
		}
		if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
	return prepareRun
}

func TestIntegrationReadinessReprepareRoundRequiresFreshEvidence(t *testing.T) {
	r, changed, intent := headChangeFixture(t)
	ctx := context.Background()
	plan, err := r.PlanDevelopment(ctx, changed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(ctx, changed, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	binding := reviewFixtureBinding()
	binding.Candidate.Digest[0]++
	binding.Gate.Digest[0]++
	binding.Tree, binding.Commit = binding.Commit, binding.Tree
	prepareRun := settleReadinessReprepareRound(t, r, binding)
	b, err := r.QueryBundle(ctx, "p", "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	queue, err := r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil {
		t.Fatal(err)
	}
	c := ReadyIntegrationCommand{Project: "p", Goal: "goal-id", Task: "task-id", Node: plan.AddNodes[3].ID, CommandID: "round2-ready", ExpectedRevision: lineageTask(b, "task-id").Graph.Revision, Candidate: intent.Candidate}
	for _, e := range queue {
		if e.Round == 2 {
			c.Reservation = e.Identity
		}
	}
	if _, err := r.ReadyIntegration(ctx, c); err == nil {
		t.Fatal("previous round candidate accepted")
	}
	c.Candidate.Binding, c.Candidate.PrepareRun = binding, prepareRun
	if _, err := r.ReadyIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "round2-publish"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	admission, err := r.AdmitIntegration(ctx, AdmitIntegrationCommand{CommandID: "round2-intent", Request: *claim.Request, Candidate: c.Candidate})
	if err != nil || !admission.MutationAllowed {
		t.Fatal(admission, err)
	}
}
