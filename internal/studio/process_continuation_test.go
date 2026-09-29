package studio

import (
	"context"
	"testing"
)

func TestProcessContinuationRequiresFreshExactApproval(t *testing.T) {
	s, process := processFixture(t)
	ctx := context.Background()
	old, err := s.Manifest(ctx, process.Lane, process.Run)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: old.ID, Lane: old.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = old.ID, old.Digest, "budget_exhausted"
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
	q := *old.Admission.Origin.WorkExecution
	q.RunID, q.ContinuationRun = "continued-process", q.RunID
	q.ContextSourceRun = q.ContinuationRun
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	material, err := CaptureCrewMaterial(old.Admission.Crew, old.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	c := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: material, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
	c.Execution.ScopeDigest = [32]byte{9}
	if _, err = s.AdmitWorkContinuation(ctx, c); err == nil {
		t.Fatal("changed scope reused old approval")
	}
	approval := old.Admission.Approval.Payload
	approval.Command, approval.ScopeDigest = "continued-approval", c.Execution.ScopeDigest
	fresh, err := approveProcessFixture(s, ctx, approval)
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.ApprovalID = fresh.ID
	next, err := s.AdmitWorkContinuation(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if next.Admission.Execution.Workspace != old.Admission.Execution.Workspace || next.Admission.Lane != old.Admission.Lane || next.Admission.Approval.ID != fresh.ID {
		t.Fatal("lost workspace or fresh approval")
	}
	c.Execution.Workspace = t.TempDir()
	if _, err = s.AdmitWorkContinuation(ctx, c); err == nil {
		t.Fatal("continuation widened workspace")
	}
}
