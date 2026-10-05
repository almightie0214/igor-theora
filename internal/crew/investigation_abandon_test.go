package crew

import "testing"

func TestInvestigationAbandonRequiresConflictPlan(t *testing.T) {
	p := RepairProposal{Contract: OutputRepairProposal, Summary: "unrecoverable conflict", Action: RepairAbandon, Investigation: &InvestigationProposal{Source: "source", ResultDigest: [32]byte{1}, ExpectedWorkflowRun: "workflow", Guidance: "conflicting requirements cannot be repaired within scope", Evidence: []string{"fixed-input"}, Conflict: &InvestigationConflict{Action: RepairAbandon}}}
	if err := ValidateRepairProposal(p); err != nil {
		t.Fatal(err)
	}
	p.Action = "observe"
	if err := ValidateRepairProposal(p); err == nil {
		t.Fatal("observe treated as abandonment")
	}
	p.Action = "continue_work"
	if err := ValidateRepairProposal(p); err == nil {
		t.Fatal("continue treated as abandonment")
	}
	p.Action = RepairAbandon
	p.Investigation.Conflict = nil
	p.Investigation.ResumeCondition = InvestigationResumeCondition{Input: "specification", Digest: [32]byte{1}}
	if err := ValidateRepairProposal(p); err == nil {
		t.Fatal("ordinary stop abandoned")
	}
}
