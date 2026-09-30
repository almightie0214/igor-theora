package flow

import "testing"

func TestTaskCompletionRestartPublicationReleasesDependency(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		downstream := validBundle().Tasks[0]
		downstream.ID, downstream.Key, downstream.Workflow.WorkflowRun = "downstream", "downstream", "downstream-graph"
		b.Tasks = append(b.Tasks, downstream)
		b.Edges = []TaskEdge{{From: b.Tasks[0].ID, To: downstream.ID, Kind: RequiresSuccess}}
	})
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	ready := completeFreshRestartReview(t, r, c)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "complete-publication"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	confirm := admitConfirmationFixture(t, r, AdmitIntegrationCommand{CommandID: "fresh-publication-intent", Request: *claim.Request, Candidate: ready.Candidate})
	if _, err = r.ConfirmIntegration(t.Context(), confirm); err != nil {
		t.Fatal(err)
	}
	assertConfirmationState(t, r, confirm)
	next, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "complete-dependent"})
	if err != nil || next.Request == nil || next.Request.Task != "downstream" {
		t.Fatal("existing dependency did not enter", next, err)
	}
}

func completeFreshRestartReview(t *testing.T, r Root, c TaskCompletionRecoveryCommand) ReadyIntegrationCommand {
	t.Helper()
	var ready ReadyIntegrationCommand
	for _, stage := range []DevelopmentStage{DevelopmentImplement, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "complete-fresh-" + string(stage)})
		if err != nil || claim.Request == nil {
			t.Fatal(stage, claim, err)
		}
		q := *claim.Request
		if stage != DevelopmentImplement && q.FreshRecovery != nil {
			t.Fatal("Implement account leaked into downstream stage", stage)
		}
		result := freshReentryStageResult(q, stage, reviewFixtureBinding())
		if stage == DevelopmentImplement {
			result = developmentStageResult(q, stage, DevelopmentSubmitted, "complete-submission")
		}
		if stage == DevelopmentFinalize {
			result = developmentStageResult(q, stage, DevelopmentFinalized, "complete-finalization")
		}
		receipt, err := r.SettleDevelopment(t.Context(), result, developmentApplication(t, r, result))
		if err != nil {
			t.Fatal(stage, err)
		}
		if receipt.Readiness != nil {
			ready = receipt.Readiness.Command
		}
	}
	return ready
}
