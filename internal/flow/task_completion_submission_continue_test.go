package flow

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestTaskCompletionNoSendWithoutSubmissionKeepsFreshRecovery(t *testing.T) {
	r, c := ownerVerifiedNoSendCompletionFixture(t)
	c.Stage = DevelopmentImplement
	c.OwnerEvidence.ContinuationReady = true
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || out.Continued || out.WorkUnit == c.SourceWork {
		t.Fatal("unrelated no-send recovery was intercepted", out, err)
	}
	assertOwnerVerifiedNoSendRecovery(t, r, c, out)
}

func unsealedSubmissionContinuationFixture(t *testing.T, scenario string) (Root, TaskCompletionRecoveryCommand, ExecutionRequest) {
	t.Helper()
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	r := integrationRoot(t)
	integrationReadyBundle(t, r, b)
	q := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "unsealed-source", Resources: map[WorkID]ExecutionResources{
		"B": {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"submission-repository", "independent-repository"}},
	}})
	selectInitialContextFixture(t, r, q)
	if _, err := r.BindWorkContext(t.Context(), BindWorkContextCommand{Project: q.Project, CommandID: "bind-source", Request: q, Session: "admitted-session", WorkspaceSourceRun: q.RunID, AccountingSourceRun: q.RunID}); err != nil {
		t.Fatal(err)
	}
	for index, id := range []string{"seal-submission", "workspace"} {
		if id == "workspace" && scenario != "independent-operation" {
			continue
		}
		if ok, err := r.ReserveExecutionOperation(t.Context(), q, id, q.Resources.OperationKeys[index]); !ok || err != nil {
			t.Fatal(id, ok, err)
		}
		if err := r.SettleExecutionOperation(t.Context(), q, id, false); err != nil {
			t.Fatal(err)
		}
	}
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "unsealed-result", "unsealed-result"
	stop.Class, stop.EffectState, stop.Outcome, stop.Outputs = "effect_unknown", "unknown", "", nil
	stop.Checkpoint, stop.RemainingWork = []byte("original retained submission checkpoint"), "correct submission scope"
	if scenario == "independent-call" {
		stop.AgentRun, stop.AssignedAgent, stop.CrewRevision = "source-agent-run", "source-agent", 1
		stop.CrewDigest, stop.ManifestDigest = [32]byte{1}, [32]byte{2}
		stop.Calls = []ExecutionCallObservation{{AgentRun: stop.AgentRun, Invocation: "invocation", Dispatch: "dispatch", Provider: "provider", Account: "account", Model: "model", Purpose: "worker", State: "effect_unknown", Reference: "studio-intent", EvidenceDigest: [32]byte{3}}}
	}
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, q, "seal-submission")
	if _, err := r.ConfirmExecutionOperation(t.Context(), ConfirmExecutionOperationCommand{Project: q.Project, CommandID: "seal-no-start", RunID: q.RunID, Operation: source.Operation, Receipt: sha256.Sum256([]byte("Studio exact submission absence")), NotStarted: true, Source: &source}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: q.Project, Source: q.RunID, CommandID: "submission-investigate"}); err != nil {
		t.Fatal(err)
	}
	analysis := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "submission-analysis"})
	failed := successResult(analysis)
	failed.CommandID, failed.ResultID = "analysis-result", "analysis-result"
	failed.Class, failed.Outcome, failed.Outputs = "fatal_failure", "", nil
	if _, err := r.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(q)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	startFromPreview(t, r, caller, preview, "submission-start")
	c, err := r.PlanTaskCompletionRecovery(t.Context(), q.Project, q.Goal, q.Task)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.OwnerEvidence = &TaskCompletionOwnerEvidence{FreshEligible: true, ContinuationReady: true, Sources: binding.Sources}
	return r, c, q
}

func TestTaskCompletionUnsealedSubmissionContinuesOriginalSession(t *testing.T) {
	r, c, original := unsealedSubmissionContinuationFixture(t, "")
	source := readOperationSource(t, r, original, "seal-submission")
	selection, err := r.QueryWorkContextSelection(t.Context(), c.Project, original.WorkflowRun, original.SessionPurpose, original.ContextKey)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !out.Continued || !out.SubmissionNotStarted || out.WorkUnit != c.SourceWork {
		t.Fatal(out, err)
	}
	if replay, err := r.RecoverTaskCompletion(t.Context(), c); err != nil || !reflect.DeepEqual(replay, out) {
		t.Fatal(replay, err)
	}
	claim := claimOperation(t, r, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "submission-continued", Resources: map[WorkID]ExecutionResources{c.SourceWork: original.Resources}})
	assertUnsealedSubmissionContinuationClaim(t, claim, original)
	after, err := r.QueryWorkContextSelection(t.Context(), c.Project, original.WorkflowRun, original.SessionPurpose, original.ContextKey)
	if err != nil || after != selection {
		t.Fatal("continuation replaced the selected Session", after, err)
	}
	retained := readOperationSource(t, r, original, "seal-submission")
	if retained.ResultDigest != source.ResultDigest || !bytes.Equal(retained.Result, source.Result) || retained.RunState != "suspended" {
		t.Fatal("original unknown result changed", retained)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), claim, "seal-submission", original.Resources.OperationKeys[0]); err != nil || !ok {
		t.Fatal("new attempt cannot submit", ok, err)
	}
}

func assertUnsealedSubmissionContinuationClaim(t *testing.T, claim, original ExecutionRequest) {
	t.Helper()
	if claim.RunID == original.RunID || claim.WorkUnit != original.WorkUnit || claim.ContinuationRun != original.RunID || claim.FreshRecovery != nil || !bytes.Equal(claim.Checkpoint, []byte("original retained submission checkpoint")) || claim.RemainingWork != "correct submission scope" || claim.ContextSourceRun != original.RunID || claim.WorkspaceSourceRun != original.RunID || claim.AccountingSourceRun != original.RunID || claim.BudgetReference != original.BudgetReference {
		t.Fatal("same work/session/accounting lineage lost", claim)
	}
}

func TestTaskCompletionUnsealedSubmissionRequiresExactOwnerEvidence(t *testing.T) {
	for _, scenario := range []string{"missing", "not-no-start", "stale-result", "studio-unsettled", "independent-operation", "independent-call", "stale-command"} {
		t.Run(scenario, func(t *testing.T) {
			r, c, q := unsealedSubmissionContinuationFixture(t, scenario)
			switch scenario {
			case "missing":
				if _, err := r.store.db.Exec(`DELETE FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, q.Project, q.RunID); err != nil {
					t.Fatal(err)
				}
			case "not-no-start", "stale-result":
				var raw []byte
				if err := r.store.db.QueryRow(`SELECT current_claim FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, q.Project, q.RunID).Scan(&raw); err != nil {
					t.Fatal(err)
				}
				var confirmed ConfirmExecutionOperationCommand
				if err := json.Unmarshal(raw, &confirmed); err != nil {
					t.Fatal(err)
				}
				if scenario == "not-no-start" {
					confirmed.NotStarted = false
				} else {
					confirmed.Source.ResultDigest[0] ^= 1
				}
				if _, err := r.store.db.Exec(`UPDATE flow_execution_operation_confirmations SET current_claim=? WHERE project=? AND run_id=? AND operation_id='seal-submission'`, canonicalJSON(confirmed), q.Project, q.RunID); err != nil {
					t.Fatal(err)
				}
			case "studio-unsettled":
				c.OwnerEvidence.FreshEligible = false
			case "stale-command":
				c.ResultDigest[0] ^= 1
			}
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("unproven continuation accepted")
			}
			var held int
			if err := r.store.db.QueryRow(`SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=? AND state='quarantined')+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, q.Project, q.RunID, q.Project, q.RunID).Scan(&held); err != nil || held != 2 {
				t.Fatal("rejection released source occupancy", held, err)
			}
			if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: q.Project, CommandID: "generic-unknown-resume", ExpectedRun: q.RunID}); !errors.Is(err, ErrResumeDenied) {
				t.Fatal("generic resume contract relaxed", err)
			}
		})
	}
}
