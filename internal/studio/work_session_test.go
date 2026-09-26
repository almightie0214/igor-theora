package studio

import (
	"context"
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
			q := *old.Admission.Origin.NodeRun
			q.RunID, q.ContinuationRun = "continued-work", q.RunID
			q.Checkpoint, _ = json.Marshal(terminal.Progress)
			q.RemainingWork = "preserve source and apply the correction"
			c := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginNodeRun, NodeRun: &q}, Crew: fix.Crew, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
			next, err := s.AdmitWorkContinuation(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if (next.Admission.Lane != old.Admission.Lane) != reset || next.Admission.Lane.Agent != old.Admission.Lane.Agent || next.Admission.CrewDigest != old.Admission.CrewDigest {
				t.Fatal("employee/session continuity", next)
			}
			if next.Admission.Execution != old.Admission.Execution || string(next.Admission.Origin.NodeRun.Checkpoint) != string(q.Checkpoint) {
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

func TestWorkSessionSelectsOnlySafeRecordedPredecessors(t *testing.T) {
	s, _, old, result := fixFixture(t, "original_implementer_resume")
	q := *old.Admission.Origin.NodeRun
	q.RunID = "retry"
	q.ReplacedRuns = []string{old.Admission.Origin.NodeRun.RunID, "not-admitted"}
	m, err := s.WorkSession(context.Background(), q)
	if err != nil || m.ID != old.ID {
		t.Fatal(m, err)
	}
	bad := q
	bad.Node = "other-work"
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
