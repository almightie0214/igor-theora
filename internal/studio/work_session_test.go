package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
)

func TestWorkSessionResumesEmployeeAndPreservesBudget(t *testing.T) {
	for _, reset := range []bool{false, true} {
		t.Run(map[bool]string{false: "resume", true: "supervised-recovery"}[reset], func(t *testing.T) {
			s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
			ctx := context.Background()
			if reset {
				terminal.Budget.Reason = "token_supervision_recovery_required"
				terminal.Budget.TokenAssessment = "flow-validated-assessment"
				raw, _ := json.Marshal(terminal)
				if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
					t.Fatal(err)
				}
			}
			q := *old.Admission.Origin.WorkExecution
			q.RunID, q.ContinuationRun = "continued-work", q.RunID
			q.ContextSourceRun = q.ContinuationRun
			q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
			q.Checkpoint, _ = json.Marshal(terminal.Progress)
			q.RemainingWork = "preserve source and apply the correction"
			c := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: fix.Crew, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
			next, err := s.AdmitWorkContinuation(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if (next.Admission.Lane != old.Admission.Lane) != reset || next.Admission.Lane.Agent != old.Admission.Lane.Agent || next.Admission.CrewDigest != old.Admission.CrewDigest {
				t.Fatal("employee/session continuity", next)
			}
			if next.Admission.Execution != old.Admission.Execution || string(next.Admission.Origin.WorkExecution.Checkpoint) != string(q.Checkpoint) {
				t.Fatal("lost work evidence")
			}
			result, _, err := s.beginLoop(ctx, LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
			if err != nil || result.Budget.InputTokens != 123 || result.Budget.Identity != terminal.Budget.Identity {
				t.Fatal("lost cumulative use", result, err)
			}
			retained, err := s.Manifest(ctx, old.Admission.Lane, old.ID)
			if err != nil || !reflect.DeepEqual(old, retained) {
				t.Fatal("rewrote prior manifest")
			}
		})
	}
}

func TestWorkSessionContinuesSettledWaitingRun(t *testing.T) {
	s, fix, old, _ := fixFixture(t, "original_implementer_resume")
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=NULL,state='waiting',reason='["quota_unavailable"]' WHERE run_id=?`, old.ID); err != nil {
		t.Fatal(err)
	}
	q := *old.Admission.Origin.WorkExecution
	q.RunID, q.ContinuationRun = "continued-waiting-work", q.RunID
	q.ContextSourceRun = q.ContinuationRun
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	c := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: fix.Crew, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
	if err := s.ValidateWorkContinuationCrew(t.Context(), q.Project, old.ID, fix.Crew); err != nil {
		t.Fatal("unchanged Crew rejected waiting continuation", err)
	}
	invalid := c
	invalid.Lane = LaneRef{}
	if _, err := s.AdmitWorkContinuation(t.Context(), invalid); err == nil {
		t.Fatal("invalid continuation admitted")
	}
	var terminal []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&terminal); err != nil || len(terminal) != 0 {
		t.Fatal("invalid continuation sealed waiting predecessor", err)
	}
	if err := s.PrepareWaitingWorkContinuation(t.Context(), q); err != nil {
		t.Fatal("waiting continuation was not prepared for workspace planning", err)
	}
	if _, err := s.WorkSession(t.Context(), q); err != nil {
		t.Fatal("prepared waiting continuation was not readable", err)
	}
	next, err := s.AdmitWorkContinuation(t.Context(), c)
	if err != nil || next.Admission.Budget.PreviousRun != old.ID {
		t.Fatal("settled waiting work did not continue", next, err)
	}
	result, err := s.workSessionResult(t.Context(), old)
	if err != nil || result.Outcome != "waiting" || result.Run != old.ID || result.ManifestDigest != old.Digest {
		t.Fatal("waiting predecessor was not sealed", result, err)
	}
}

func TestWorkSessionRejectsUnsettledWaitingRun(t *testing.T) {
	s, fix, old, _ := fixFixture(t, "original_implementer_resume")
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=NULL,state='waiting',reason='["settlement_confirmation_required"]' WHERE run_id=?`, old.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		budget, err := loadRunBudget(t.Context(), tx, old.ID)
		if err != nil {
			return err
		}
		budget.UnsettledEffects = []string{"unknown-call"}
		return saveBudget(t.Context(), tx, old.ID, &budget)
	}); err != nil {
		t.Fatal(err)
	}
	q := *old.Admission.Origin.WorkExecution
	q.RunID, q.ContinuationRun = "unsafe-waiting-work", q.RunID
	q.ContextSourceRun = q.ContinuationRun
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	c := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: fix.Crew, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
	if err := s.ValidateWorkContinuationCrew(t.Context(), q.Project, old.ID, fix.Crew); err == nil {
		t.Fatal("unsettled waiting work passed continuation preflight")
	}
	if err := s.PrepareWaitingWorkContinuation(t.Context(), q); err == nil {
		t.Fatal("unsettled waiting work passed workspace preparation")
	}
	if _, err := s.AdmitWorkContinuation(t.Context(), c); err == nil {
		t.Fatal("unsettled waiting work continued")
	}
	var terminal []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&terminal); err != nil || len(terminal) != 0 {
		t.Fatal("unsettled waiting predecessor was sealed", err)
	}
}

func TestWorkSessionSelectsOnlySafeRecordedPredecessors(t *testing.T) {
	s, _, old, result := fixFixture(t, "original_implementer_resume")
	q := *old.Admission.Origin.WorkExecution
	q.RunID = "retry"
	q.ReplacedRuns = []string{old.Admission.Origin.WorkExecution.RunID, "not-admitted"}
	q.ContextSourceRun = old.Admission.Origin.WorkExecution.RunID
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	m, err := s.WorkSession(context.Background(), q)
	if err != nil || m.ID != old.ID {
		t.Fatal(m, err)
	}
	bad := q
	bad.WorkUnit = "other-work"
	if _, err = s.WorkSession(context.Background(), bad); err == nil {
		t.Fatal("cross-work session selected")
	}
	result.Budget.UnsettledEffects = []string{"unknown-call"}
	raw, _ := json.Marshal(result)
	if _, err = s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.WorkSession(context.Background(), q); err == nil {
		t.Fatal("unsettled work resumed")
	}
}

func TestReviewerContinuationKeepsIndependentReviewSession(t *testing.T) {
	s, c := reviewerFixture(t)
	ctx := context.Background()
	c.Request.ReplacedRuns = []string{"never-admitted"}
	old, err := s.AdmitReviewer(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: old.ID, Lane: old.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = old.ID, old.Digest, "budget_exhausted"
	result.Progress = ProgressCheckpoint{Step: 1, Report: "reviewed the first file"}
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
	c.Request.RunID, c.Request.ContinuationRun = "review-continued", c.Request.RunID
	c.Request.ContextSourceRun = c.Request.ContinuationRun
	c.Request.WorkspaceSourceRun, c.Request.AccountingSourceRun = c.Request.ContextSourceRun, c.Request.ContextSourceRun
	c.Request.ReplacedRuns = nil
	next, err := s.AdmitReviewer(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if next.Admission.Lane != old.Admission.Lane || next.Admission.Budget.PreviousRun != old.ID || !reflect.DeepEqual(next.Admission.Review, old.Admission.Review) {
		t.Fatal("lost independent reviewer session")
	}
	replay, err := s.AdmitReviewer(ctx, c)
	if err != nil || !reflect.DeepEqual(next, replay) {
		t.Fatal("continued Reviewer admission did not replay exactly", replay, err)
	}
	c.Request.RunID = "changed-packet"
	c.Acceptance = "changed acceptance"
	if _, err = s.AdmitReviewer(ctx, c); err == nil {
		t.Fatal("changed candidate work reused old review")
	}
}

func TestFixSupervisedRecoveryCanContinueAgain(t *testing.T) {
	s, c, source, _ := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	first, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.beginLoop(ctx, LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.ManifestDigest, r.Outcome = first.ID, first.Digest, "budget_exhausted"
	r.Budget.Reason, r.Budget.TokenAssessment = "token_supervision_recovery_required", "validated-assessment"
	if err = s.recordBudget(ctx, first.ID, *r.Budget); err != nil {
		t.Fatal(err)
	}
	if err = s.saveLoop(ctx, &r); err != nil {
		t.Fatal(err)
	}
	c.Request.RunID, c.Request.ContinuationRun = "recovered-fix", c.Request.RunID
	c.Request.ContextSourceRun = c.Request.ContinuationRun
	c.Request.WorkspaceSourceRun, c.Request.AccountingSourceRun = c.Request.ContextSourceRun, c.Request.ContextSourceRun
	recovered, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Admission.Lane == source.Admission.Lane {
		t.Fatal("supervised recovery did not create a Lane")
	}
	r, _, err = s.beginLoop(ctx, LoopCommand{Run: recovered.ID, Lane: recovered.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.ManifestDigest, r.Outcome = recovered.ID, recovered.Digest, "budget_exhausted"
	if err = s.saveLoop(ctx, &r); err != nil {
		t.Fatal(err)
	}
	c.Request.RunID, c.Request.ContinuationRun = "continue-recovered-fix", c.Request.RunID
	c.Request.ContextSourceRun = c.Request.ContinuationRun
	c.Request.WorkspaceSourceRun, c.Request.AccountingSourceRun = c.Request.ContextSourceRun, c.Request.ContextSourceRun
	// The assignment source remains in its original Lane; only current work moved.
	c.PreviousLane = source.Admission.Lane
	next, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if next.Admission.Lane != recovered.Admission.Lane || next.Admission.Fix.PreviousRun != recovered.ID {
		t.Fatal("lost recovered session")
	}
}
