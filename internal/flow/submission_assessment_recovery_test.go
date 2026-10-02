package flow

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func settleSubmissionAssessmentFixture(t *testing.T, r Root, q ExecutionRequest, id, advice string) SettleCommand {
	t.Helper()
	request, _ := flowAllocationRequest(t, r, q, 1)
	request.Observation.Run = "studio-" + id
	request.Observation.Work = id
	request.ID = request.Identity()
	a := budgetplan.Assessment{Request: request.ID, State: advice, Evidence: []string{"independent budget checkpoint assessment"}}
	if advice == "recovery_required" {
		a.Recovery = "inspect retained submission context"
	}
	if _, err := r.AllocateTokens(t.Context(), q, request, a, allocationTestGuard); err != nil {
		t.Fatal(err)
	}
	result := successResult(q)
	result.CommandID, result.ResultID = id, id
	result.Class, result.Outputs, result.Outcome = "budget_exhausted", nil, ""
	result.TokenAssessment, result.Checkpoint = request.ID, []byte("retained submission checkpoint")
	result.AgentRun, result.AssignedAgent, result.CrewRevision = request.Observation.Run, "worker", 1
	result.CrewDigest, result.ManifestDigest = [32]byte{1}, [32]byte{2}
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	return result
}

func exhaustedSubmissionAssessmentFixture(t *testing.T) (Root, ExecutionRequest, ExecutionRequest, SettleCommand) {
	t.Helper()
	r, q, original := submissionRecoveredClaim(t)
	var result SettleCommand
	for i := 0; i < 2; i++ {
		result = settleSubmissionAssessmentFixture(t, r, q, fmt.Sprint("assessment-", i), "recovery_required")
		if i == 0 {
			q = claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "assessment-retry"})
		}
	}
	return r, q, original, result
}

func TestSubmissionAssessmentRecoveryContinuesSameWorkAfterExhaustion(t *testing.T) {
	r, source, original, result := exhaustedSubmissionAssessmentFixture(t)
	if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: source.Project, CommandID: "ordinary-budget-resume", ExpectedRun: source.RunID}); !errors.Is(err, ErrResumeDenied) {
		t.Fatal("generic budget resume widened", err)
	}
	caller := ownerWakeCaller(source)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: source.Project, Goal: source.Goal, Task: source.Task}, StartExact)
	start := startCommand(preview, "assessment-owner-start")
	start.SessionRecovery = map[string]SessionRecoveryEvidence{source.RunID: {WorkflowRun: source.WorkflowRun, Session: "admitted-session"}}
	if _, err := r.StartExecution(t.Context(), caller, start); err != nil {
		t.Fatal(err)
	}
	c, err := r.PlanTaskCompletionRecovery(t.Context(), source.Project, source.Goal, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.OwnerEvidence = &TaskCompletionOwnerEvidence{FreshEligible: true, ContinuationReady: true, Sources: binding.Sources, PreflightStop: submissionAssessmentPreflightFixture(result)}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !out.Continued || out.WorkUnit != source.WorkUnit || out.SubmissionNotStarted {
		t.Fatal("supervisor recovery replaced source", out, err)
	}
	assertSubmissionAssessmentReplay(t, r, c, out, original)
	next := claimOperation(t, r, ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "assessment-continued"})
	assertSubmissionAssessmentLineage(t, r, next, original, source, result)
}

func submissionAssessmentPreflightFixture(result SettleCommand) *TaskCompletionPreflightStop {
	return &TaskCompletionPreflightStop{SourceRun: result.RunID, AgentRun: result.AgentRun, TokenAssessment: result.TokenAssessment, ManifestDigest: result.ManifestDigest}
}

func assertSubmissionAssessmentReplay(t *testing.T, r Root, c TaskCompletionRecoveryCommand, want TaskCompletionRecoveryReceipt, original ExecutionRequest) {
	t.Helper()
	replay, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || replay.Command.CommandID != want.Command.CommandID || replay.SourceRun != want.SourceRun || replay.WorkUnit != want.WorkUnit {
		t.Fatal("owner continuation replay changed", replay, err)
	}
	var effect string
	if err := r.store.db.QueryRow(`SELECT json_extract(result,'$.EffectState') FROM flow_execution_records WHERE project=? AND id=?`, original.Project, original.RunID).Scan(&effect); err != nil || effect != "unknown" {
		t.Fatal("original result rewritten", effect, err)
	}
}

func TestSubmissionAssessmentStopPreservesIndependentBoundaries(t *testing.T) {
	q := ExecutionRequest{Project: "p", RunID: "r"}
	base := SettleCommand{Project: q.Project, RunID: q.RunID, Class: "budget_exhausted", EffectState: "settled", Checkpoint: []byte("checkpoint"), TokenAssessment: "assessment", AgentRun: "worker"}
	for _, change := range []func(*SettleCommand){
		func(r *SettleCommand) { r.Stop = &WorkStop{Reason: "user stop"} },
		func(r *SettleCommand) { r.Outcome = "cancelled" },
		func(r *SettleCommand) { r.EffectState = "unknown" },
		func(r *SettleCommand) { r.Checkpoint = nil },
	} {
		result := base
		change(&result)
		if submissionAssessmentStop(result, q) {
			t.Fatal("independent boundary waived", result)
		}
	}
}

func assertSubmissionAssessmentLineage(t *testing.T, r Root, next, original, source ExecutionRequest, result SettleCommand) {
	t.Helper()
	if next.WorkUnit != original.WorkUnit || next.ContinuationRun != source.RunID || !bytes.Equal(next.Checkpoint, result.Checkpoint) || next.BudgetReference != source.BudgetReference {
		t.Fatal("checkpoint or budget lineage lost", next)
	}
	assertSubmissionRecoveryEvidence(t, r, next, original)
	selection, err := r.QueryWorkContextSelection(t.Context(), next.Project, next.WorkflowRun, next.SessionPurpose, next.ContextKey)
	if err != nil || selection.Session != "admitted-session" {
		t.Fatal("selected Session changed", selection, err)
	}
}

func TestSubmissionAssessmentRecoveryRejectsInvalidOwnerEvidence(t *testing.T) {
	for _, scenario := range []string{"missing-submission-proof", "wrong-agent-run", "unsettled-studio", "wrong-advice"} {
		t.Run(scenario, func(t *testing.T) {
			r, q, _ := submissionRecoveredClaim(t)
			advice := "recovery_required"
			if scenario == "wrong-advice" {
				advice = "complete"
			}
			result := settleSubmissionAssessmentFixture(t, r, q, "invalid-assessment", advice)
			if scenario == "missing-submission-proof" {
				if _, err := r.store.db.Exec(`DELETE FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, q.Project, q.ContinuationRun); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "wrong-agent-run" {
				result.AgentRun = "unrelated-studio-run"
			}
			c := TaskCompletionRecoveryCommand{Project: q.Project, SourceRun: q.RunID, Stage: DevelopmentImplement, OwnerEvidence: &TaskCompletionOwnerEvidence{FreshEligible: scenario != "unsettled-studio", ContinuationReady: true, PreflightStop: submissionAssessmentPreflightFixture(result)}}
			err := r.store.write(t.Context(), func(tx *sql.Tx) error {
				if scenario == "wrong-agent-run" {
					return validateSubmissionRecoveryAssessment(t.Context(), tx, q, result)
				}
				_, err := resumeSubmissionAssessmentRecovery(t.Context(), tx, c, q)
				return err
			})
			if err == nil {
				t.Fatal("unproven semantic continuation admitted")
			}
		})
	}
}
