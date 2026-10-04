package flow

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
)

func unsealedSubmissionContinuationFixture(t *testing.T, scenario string, configure ...func(*GoalBundle)) (Root, TaskCompletionRecoveryCommand, ExecutionRequest) {
	t.Helper()
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	for _, apply := range configure {
		apply(&b)
	}
	r := integrationRoot(t)
	integrationReadyBundle(t, r, b)
	work := currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, "B")
	q := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "unsealed-source", Resources: map[WorkID]ExecutionResources{
		work: {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"submission-repository", "independent-repository"}},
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
	startSubmissionAnalysisRecoveryFixture(t, r, q, scenario)
	return r, TaskCompletionRecoveryCommand{Project: q.Project, Goal: q.Goal, Task: q.Task, CommandID: "old-submission-recovery", ExpectedWorkflowRun: q.WorkflowRun, SourceWork: q.WorkUnit, SourceRun: q.RunID, ResultDigest: source.ResultDigest, Stage: DevelopmentImplement, OwnerEvidence: &TaskCompletionOwnerEvidence{FreshEligible: true, ContinuationReady: true}}, q
}

func startSubmissionAnalysisRecoveryFixture(t *testing.T, r Root, q ExecutionRequest, scenario string) {
	t.Helper()
	analysis := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "submission-analysis"})
	failed := successResult(analysis)
	failed.CommandID, failed.ResultID = "analysis-result", "analysis-result"
	failed.Class, failed.Outcome, failed.Outputs = "fatal_failure", "", nil
	if scenario == "resumed-analysis" || scenario == "pending-analysis" || scenario == "race-analysis" {
		failed.Class, failed.Reason = "parked", "waiting"
		failed.Checkpoint, failed.RemainingWork = []byte("retained analysis checkpoint"), "inspect retained submission"
		if scenario == "race-analysis" {
			failed.Reason = "work_blocked"
			failed.Stop = &WorkStop{Reason: "owner evidence required", Completed: []string{}, Remaining: []string{failed.RemainingWork}, Evidence: []string{"source:submission"}, ResumeCondition: "owner evidence changes", NextAction: "inspect owner evidence"}
		}
	}
	if _, err := r.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}

	if scenario == "resumed-analysis" {
		if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: q.Project, CommandID: "resume-analysis", ExpectedRun: analysis.RunID}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskCompletionNewStartDoesNotBorrowSubmissionOrAnalysis(t *testing.T) {
	for _, scenario := range []string{"", "resumed-analysis", "pending-analysis", "independent-operation", "independent-call"} {
		t.Run(scenario, func(t *testing.T) {
			r, c, source := unsealedSubmissionContinuationFixture(t, scenario)
			before := readOperationSource(t, r, source, "seal-submission")
			if scenario == "resumed-analysis" {
				_, err := r.StopExecution(t.Context(), ownerWakeCaller(source), StopExecutionCommand{Target: ExecutionTarget{Project: source.Project, Goal: source.Goal, Task: source.Task}, CommandID: "stop-analysis", Reason: "new attempt"})
				if err != nil {
					t.Fatal(err)
				}
			}
			start := requestOwnerStart(t, r, source, "new-submission-start")
			if len(start.Paths) != 0 || len(start.Sources) != 0 || start.Workflows[0].WorkflowRun == source.WorkflowRun {
				t.Fatal(start)
			}
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("new Start authorized old recovery")
			}
			next := claimFreshSubmissionFixture(t, r, source)
			assertFreshSubmissionIdentity(t, r, next, source)
			after := readOperationSource(t, r, source, "seal-submission")
			if before.ResultDigest != after.ResultDigest || !bytes.Equal(before.Result, after.Result) {
				t.Fatal("old unknown rewritten")
			}
		})
	}
}
func TestTaskCompletionSameStartResumesOnlyInvestigation(t *testing.T) {
	r, c, source := unsealedSubmissionContinuationFixture(t, "resumed-analysis")
	analysis := claimOperation(t, r, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "running-analysis"})
	if analysis.WorkflowRun != source.WorkflowRun || analysis.WorkUnit == source.WorkUnit {
		t.Fatal(analysis)
	}
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 1 || items[0].Analysis == nil {
		t.Fatal(items, err)
	}
	node := WorkUnit{ID: analysis.WorkUnit}
	item := InvestigationQuery{Analysis: &InvestigationReceipt{WorkUnit: node.ID}, State: WorkRunning}
	retired, err := retireUnacceptedInvestigation(t.Context(), nil, source, node, item)
	if retired || !errors.Is(err, ErrTaskCompletionAnalysisActive) {
		t.Fatal("active analysis guard lost", retired, err)
	}
	assertOriginalSubmissionUnknown(t, r, source)
}
func TestTaskCompletionUnsealedSubmissionRequiresExactOwnerEvidence(t *testing.T) {
	for _, scenario := range []string{"missing", "not-no-start", "stale-result", "studio-unsettled", "independent-operation", "independent-call"} {
		t.Run(scenario, func(t *testing.T) {
			r, c, q := unsealedSubmissionContinuationFixture(t, scenario)
			switch scenario {
			case "missing":
				if _, err := r.store.db.Exec("DELETE FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'", q.Project, q.RunID); err != nil {
					t.Fatal(err)
				}
			case "stale-result":
				c.ResultDigest[0] ^= 1
			case "not-no-start":
				removeSubmissionNoStartProof(t, r, q)
			case "studio-unsettled":
				c.OwnerEvidence.FreshEligible = false
			}
			err := r.store.write(t.Context(), func(tx *sql.Tx) error { _, err := resumeUnsealedSubmission(t.Context(), tx, c, q); return err })
			if err == nil {
				t.Fatal("unverified effect released source")
			}
			assertOriginalSubmissionUnknown(t, r, q)
			if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: q.Project, CommandID: "generic-unknown-resume", ExpectedRun: q.RunID}); !errors.Is(err, ErrResumeDenied) {
				t.Fatal(err)
			}
		})
	}
}

func removeSubmissionNoStartProof(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	var raw []byte
	if err := r.store.db.QueryRow("SELECT current_claim FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'", q.Project, q.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var proof ConfirmExecutionOperationCommand
	if err := json.Unmarshal(raw, &proof); err != nil {
		t.Fatal(err)
	}
	proof.NotStarted = false
	if _, err := r.store.db.Exec("UPDATE flow_execution_operation_confirmations SET current_claim=? WHERE project=? AND run_id=? AND operation_id='seal-submission'", canonicalJSON(proof), q.Project, q.RunID); err != nil {
		t.Fatal(err)
	}
}

func TestTaskCompletionUnsealedSubmissionExactProofRemainsValid(t *testing.T) {
	r, c, q := unsealedSubmissionContinuationFixture(t, "")
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error { return validateUnsealedSubmissionConfirmation(t.Context(), tx, c) }); err != nil {
		t.Fatal(err)
	}
	assertOriginalSubmissionUnknown(t, r, q)
}
func assertOriginalSubmissionUnknown(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	source := readOperationSource(t, r, q, "seal-submission")
	if source.RunState != "suspended" {
		t.Fatal(source.RunState)
	}
	var effect string
	if err := r.store.db.QueryRow("SELECT json_extract(result,'$.EffectState') FROM flow_execution_records WHERE project=? AND id=?", q.Project, q.RunID).Scan(&effect); err != nil || effect != "unknown" {
		t.Fatal(effect, err)
	}
}
func TestTaskCompletionRetirementPreservesActiveAnalysisGuard(t *testing.T) {
	node := WorkUnit{ID: "analysis"}
	item := InvestigationQuery{Analysis: &InvestigationReceipt{WorkUnit: node.ID}, State: WorkRunning}
	retired, err := retireUnacceptedInvestigation(t.Context(), nil, ExecutionRequest{}, node, item)
	if retired || !errors.Is(err, ErrDevelopmentExpansion) || !errors.Is(err, ErrTaskCompletionAnalysisActive) {
		t.Fatal(retired, err)
	}
}
