package flow

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationReadinessReceiptFailureRollsBackReview(t *testing.T) {
	for _, phase := range []string{"readiness", "result", "projection"} {
		t.Run(phase, func(t *testing.T) {
			r, c := integrationReviewFixture(t)
			ctx := context.Background()
			a := developmentApplication(t, r, c)
			before := developmentCounts(t, r)
			statement := "CREATE TRIGGER readiness_fail BEFORE INSERT ON flow_receipts WHEN NEW.command_id='development-ready-" + c.RunID + "' BEGIN SELECT RAISE(ABORT,'receipt failure'); END"
			if phase == "result" {
				statement = "CREATE TRIGGER readiness_fail BEFORE INSERT ON flow_receipts WHEN NEW.command_id='" + c.CommandID + "' BEGIN SELECT RAISE(ABORT,'result failure'); END"
			}
			if phase == "projection" {
				statement = "CREATE TRIGGER readiness_fail BEFORE UPDATE ON flow_goals WHEN EXISTS(SELECT 1 FROM flow_receipts WHERE command_id='development-ready-" + c.RunID + "') BEGIN SELECT RAISE(ABORT,'projection failure'); END"
			}
			if _, err := r.store.db.Exec(statement); err != nil {
				t.Fatal(err)
			}
			if _, err := r.SettleDevelopment(ctx, c, a); err == nil {
				t.Fatal("receipt fault ignored")
			}
			assertReviewReadinessUnsettled(t, r, c)
			assertDevelopmentObservationDelta(t, r, c, before)
			if _, err := r.store.db.Exec("DROP TRIGGER readiness_fail"); err != nil {
				t.Fatal(err)
			}
			if _, err := r.SettleDevelopment(ctx, c, a); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIntegrationReadinessRequiresTrustedEvidence(t *testing.T) {
	r, c := integrationReviewFixture(t)
	c.ReviewIntegration = nil
	if _, err := r.SettleDevelopment(context.Background(), c, developmentApplication(t, r, c)); err == nil {
		t.Fatal("missing external evidence accepted")
	}
	assertReviewReadinessUnsettled(t, r, c)
	targetless, result := startDevelopmentSettlement(t, developmentSettlementBundle())
	result.ReviewIntegration = &IntegrationCandidateEvidence{Binding: reviewFixtureBinding()}
	if _, err := targetless.SettleDevelopment(context.Background(), result, developmentApplication(t, targetless, result)); err == nil {
		t.Fatal("evidence on unrelated result accepted")
	}
}

func TestIntegrationReadinessDoesNotBypassPause(t *testing.T) {
	r, c := integrationReviewFixture(t)
	ctx := context.Background()
	caller := ExecutionControlCaller{Project: c.Project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
	pause := SetExecutionPausedCommand{Project: c.Project, CommandID: "pause", ExpectedScopeRevision: 1, Paused: true, Reason: "operator pause"}
	if _, err := r.SetExecutionPaused(ctx, caller, pause); err != nil {
		t.Fatal(err)
	}
	receipt, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c))
	if err != nil || receipt.Readiness == nil {
		t.Fatal(receipt, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "paused-publish"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_paused" {
		t.Fatal(claim, err)
	}
	pause.CommandID, pause.ExpectedRevision, pause.Paused = "resume", 1, false
	if _, err := r.SetExecutionPaused(ctx, caller, pause); err != nil {
		t.Fatal(err)
	}
	claim, err = r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "resumed-publish"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != receipt.Readiness.Command.WorkUnit {
		t.Fatal(claim, err)
	}
}

func settleReadinessReprepareRound(t *testing.T, r Root, binding ReviewBinding) (SettleCommand, DevelopmentExpansionApplication) {
	t.Helper()
	ctx := context.Background()
	for i, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "round2-" + string(stage)})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		q := *claim.Request
		outcomes := []DevelopmentOutcome{DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
		result := developmentStageResult(q, stage, outcomes[i], "round2-result-"+string(stage))
		result.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
		switch stage {
		case DevelopmentPrepare:
			setRoundPayload(t, &result, struct{ Candidate ReviewCandidateReference }{binding.Candidate})
		case DevelopmentGate:
			setRoundPayload(t, &result, ReviewGateEvidence{Binding: binding, Outcome: "pass"})
		case DevelopmentReview:
			setRoundPayload(t, &result, ReviewVerdict{Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
			result.ReviewIntegration = reviewIntegrationFixture(q, binding)
			return result, developmentApplication(t, r, result)
		}
		if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("missing review")
	return SettleCommand{}, DevelopmentExpansionApplication{}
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
	c, a := settleReadinessReprepareRound(t, r, binding)
	fresh := c.ReviewIntegration
	old := intent.Candidate
	c.ReviewIntegration = &old
	assertUnobservedReviewCandidateRejected(t, r, c)

	c.ReviewIntegration = fresh
	receipt, err := r.SettleDevelopment(ctx, c, a)
	if err != nil || receipt.Readiness == nil || receipt.Readiness.Command.WorkUnit != plan.AddUnits[3].ID {
		t.Fatal(receipt, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, c.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "round2-publish"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	admission, err := r.AdmitIntegration(ctx, AdmitIntegrationCommand{CommandID: "round2-intent", Request: *claim.Request, Candidate: *fresh})
	if err != nil || !admission.MutationAllowed {
		t.Fatal(admission, err)
	}
}

func assertUnobservedReviewCandidateRejected(t *testing.T, r Root, c SettleCommand) {
	t.Helper()
	q := readReviewClaimForFixture(t, r, c)
	material, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	inputs := material.Inputs
	inputs["review"] = ClaimArtifact{Payload: c.Outputs[0].Payload}
	if err = validateIntegrationEvidence(*c.ReviewIntegration, *q.Integration, inputs); err == nil {
		t.Fatal("previous round candidate accepted")
	}
}
