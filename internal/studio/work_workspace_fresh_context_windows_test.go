package studio

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestFreshRecoveryFirstWorkerAndSupervisorExcludeOldProgress(t *testing.T) {
	s, old, allocation := freshWorkerOldProgressFixture(t)
	captured, err := CaptureCrewMaterial(old.Admission.Crew, old.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	admission := recoveryCommand(t, old, captured)
	admission.Origin.WorkExecution.RemainingWork = ""
	admission.Execution.Workspace = t.TempDir()
	prepareFreshRecoverySession(t, s, &admission)
	fresh, err := s.AdmitFreshWork(t.Context(), admission)
	if err != nil {
		t.Fatal(err)
	}
	command := LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane}
	result, _, err := s.beginLoop(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	executor := NewAgentExecutor(s, ExecutionAuthority{})
	view, _, err := executor.prepareCodexLoop(t.Context(), command, fresh, *result.Budget, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.appendWorkBudgetCorrection(t.Context(), fresh.ID, view.Invocation, allocation); err != nil {
		t.Fatal(err)
	}
	assertFreshWorkerContext(t, old, fresh, view, result)
	assertFreshSupervisorContext(t, s, command, result, allocation)
	assertFreshRunKeepsNewProgress(t, s, executor, command, view)
	assertOldRecoveryContextPreserved(t, s, old)
}

func freshWorkerOldProgressFixture(t *testing.T) (*Store, RunManifest, budgetplan.Allocation) {
	t.Helper()
	s, dispatch, _ := configuredProductionRoute(t, true, func(c *AdmissionCommand, r *admittedRoute) {
		tokenPolicyFixture(t, c, r)
		c.Origin.WorkExecution.Material.TaskObjective = "ORIGINAL_TASK_INPUT"
	}, "OLD_TRANSCRIPT_ONLY")
	update := emptyActiveWorkUpdate(initialActiveWorkRevision)
	update.RemainingWork = []ActiveWorkChange{{Operation: "add", ID: "old-work", Value: "OLD_ACTIVE_WORK_ONLY"}}
	if _, err := s.applyActiveWorkUpdate(t.Context(), dispatch.Lane, activeWorkCall(t, dispatch.Run, dispatch.Request.ID, "old-active-work", update)); err != nil {
		t.Fatal(err)
	}
	old, err := s.Manifest(t.Context(), dispatch.Lane, dispatch.Run)
	if err != nil {
		t.Fatal(err)
	}
	command := LoopCommand{Run: old.ID, Lane: old.Admission.Lane}
	result, _, err := s.beginLoop(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = old.ID, old.Digest, "budget_exhausted"
	result.Progress = ProgressCheckpoint{Step: 3, Guidance: "OLD_CHECKPOINT_ONLY", ContextView: dispatch.ContextView}
	result.Budget.Checkpoint, result.Budget.CheckpointRun = result.Progress, old.ID
	result.Budget.RemainingWork = "OLD_REMAINING_ONLY"
	result.Budget.InputTokens = 23
	if err = s.recordBudget(t.Context(), old.ID, *result.Budget); err != nil {
		t.Fatal(err)
	}
	allocation := recordOldSupervisorCorrection(t, s, command, result, old)
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	return s, old, allocation
}

func recordOldSupervisorCorrection(t *testing.T, s *Store, command LoopCommand, result LoopResult, old RunManifest) budgetplan.Allocation {
	t.Helper()
	observation, err := s.tokenObservation(t.Context(), command, &result, true)
	if err != nil {
		t.Fatal(err)
	}
	allocation := budgetplan.Allocation{Policy: *old.Admission.Budget.Allocation, SourceRun: string(old.ID), Position: 1, Total: 1000, Plan: "OLD_PLAN_ONLY", Correction: "OLD_CORRECTION_ONLY"}
	request := budgetplan.Request{Observation: observation, Allocation: allocation}
	request.ID = request.Identity()
	if _, err = s.prepareTokenAssessment(t.Context(), command, request); err != nil {
		t.Fatal(err)
	}
	assessment := budgetplan.Assessment{Request: request.ID, Plan: allocation.Plan, Correction: allocation.Correction}
	raw, err := json.Marshal(assessment)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO studio_token_results VALUES(?,?)`, request.ID, raw); err != nil {
		t.Fatal(err)
	}
	return allocation
}

func assertFreshWorkerContext(t *testing.T, old, fresh RunManifest, view ContextView, result LoopResult) {
	t.Helper()
	if fresh.Admission.Session == old.Admission.Session || fresh.Admission.SessionSource != nil || view.Invocation == nil || view.State != "ready" {
		t.Fatal("fresh worker did not receive a fresh ready context", view)
	}
	if result.Budget.Checkpoint != (ProgressCheckpoint{}) || result.Budget.CheckpointRun != "" || result.Budget.InputTokens != 23 {
		t.Fatalf("fresh work state: checkpoint_run=%s checkpoint_guidance=%q remaining=%q input_tokens=%d", result.Budget.CheckpointRun, result.Budget.Checkpoint.Guidance, result.Budget.RemainingWork, result.Budget.InputTokens)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalTaskWithoutOldProgress(t, raw)
}

func assertFreshSupervisorContext(t *testing.T, s *Store, command LoopCommand, result LoopResult, allocation budgetplan.Allocation) {
	t.Helper()
	observation, err := s.tokenObservation(t.Context(), command, &result, true)
	if err != nil {
		t.Fatal(err)
	}
	request := budgetplan.Request{Observation: observation, Allocation: allocation}
	request.ID = request.Identity()
	request, err = s.prepareTokenAssessment(t.Context(), command, request)
	if err != nil {
		t.Fatal(err)
	}
	if len(request.History) != 0 {
		t.Fatal("old supervisor assessment became current history", request.History)
	}
	logical := "supervisor-" + request.ID
	selected, _, err := s.SelectCall(t.Context(), SelectionCommand{Lane: command.Lane, Run: command.Run, Invocation: logical, Dispatch: logical + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.prepareTokenRequest(t.Context(), command, request, selected, logical)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalTaskWithoutOldProgress(t, raw)
}

func assertOriginalTaskWithoutOldProgress(t *testing.T, raw []byte) {
	t.Helper()
	if !bytes.Contains(raw, []byte("ORIGINAL_TASK_INPUT")) {
		t.Fatal("original Task input disappeared", string(raw))
	}
	for _, marker := range []string{"OLD_TRANSCRIPT_ONLY", "OLD_ACTIVE_WORK_ONLY", "OLD_CHECKPOINT_ONLY", "OLD_REMAINING_ONLY", "OLD_PLAN_ONLY", "OLD_CORRECTION_ONLY"} {
		if bytes.Contains(raw, []byte(marker)) {
			t.Fatal("old current-work instruction leaked", marker, string(raw))
		}
	}
}

func assertFreshRunKeepsNewProgress(t *testing.T, s *Store, executor *AgentExecutor, command LoopCommand, view ContextView) {
	t.Helper()
	update := emptyActiveWorkUpdate(initialActiveWorkRevision)
	update.RemainingWork = []ActiveWorkChange{{Operation: "add", ID: "new-work", Value: "NEW_PROGRESS_ONLY"}}
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, command.Run, view.Invocation.ID, "new-active-work", update)); err != nil {
		t.Fatal(err)
	}
	head, err := s.ContextHead(t.Context(), command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	composer := codexCallComposer{agent: executor, command: command, view: view}
	next := cloneInvocationRequest(*view.Invocation)
	if err = composer.applyActiveWork(t.Context(), &next); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("NEW_PROGRESS_ONLY")) {
		t.Fatal("FreshRecovery provenance reset the next call's ActiveWork")
	}
	resumed := cloneInvocationRequest(*head.Invocation)
	restored, err := composer.restorePreparedInvocation(t.Context(), &resumed, head)
	if err != nil || !restored || !reflect.DeepEqual(resumed, *head.Invocation) {
		t.Fatal("same-Run prepared invocation did not replay exactly", err)
	}
}

func assertOldRecoveryContextPreserved(t *testing.T, s *Store, old RunManifest) {
	t.Helper()
	head, err := s.ContextHead(t.Context(), old.Admission.Lane, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(head)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("OLD_ACTIVE_WORK_ONLY")) {
		t.Fatal("fresh context removed historical ActiveWork")
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_token_results r JOIN studio_token_assessments a ON a.event=r.event WHERE a.run_id=?`, old.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("fresh context changed supervisor history", count, err)
	}
}
