package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestRepairReleaseRejectsChangedSourceAndProposal(t *testing.T) {
	c := flow.ConflictRepairCommand{Project: "p", Goal: "g", Task: "t", Target: "target", SourceRevision: flow.GraphRevision{ID: "graph", Revision: 2}, Incident: "incident", AnalysisRun: "analysis", ProposalArtifact: "proposal", ProposalDigest: [32]byte{1}}
	n := flow.IntegrationConflictNotification{Project: c.Project, Goal: c.Goal, Task: c.Task, Target: c.Target, Revision: c.SourceRevision, Receipt: &flow.IntegrationConflictReceipt{Incident: c.Incident}}
	a := flow.ConflictAnalysisQuery{State: flow.NodeSucceeded, AcceptedRun: c.AnalysisRun, Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: c.ProposalArtifact}, Digest: c.ProposalDigest}}
	if !repairReleaseSourceMatches(c, n, a) {
		t.Fatal("exact accepted source rejected")
	}
	for name, change := range map[string]func(*flow.ConflictRepairCommand){
		"task":            func(c *flow.ConflictRepairCommand) { c.Task = "other" },
		"source revision": func(c *flow.ConflictRepairCommand) { c.SourceRevision.Revision++ },
		"incident":        func(c *flow.ConflictRepairCommand) { c.Incident = "other" },
		"analysis":        func(c *flow.ConflictRepairCommand) { c.AnalysisRun = "other" },
		"artifact":        func(c *flow.ConflictRepairCommand) { c.ProposalArtifact = "other" },
		"digest":          func(c *flow.ConflictRepairCommand) { c.ProposalDigest[0]++ },
	} {
		t.Run(name, func(t *testing.T) {
			bad := c
			change(&bad)
			if repairReleaseSourceMatches(bad, n, a) {
				t.Fatal("changed evidence could release a reservation")
			}
		})
	}
	a.State = flow.NodeParked
	if repairReleaseSourceMatches(c, n, a) {
		t.Fatal("unaccepted analysis could release reservation")
	}
}

func TestRepairReleaseRequiresActionAssignmentBeforeMutation(t *testing.T) {
	a := maestroRepairAssessment{EffectsSettled: true, BudgetAvailable: true, WithinScope: true, RemainingRepairs: 1,
		Allowed: []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictReprepare}, Lineage: flow.FixLineage{SourceRun: "analysis"}}
	c := flow.ConflictRepairCommand{AnalysisRun: "analysis", Action: flow.ConflictOriginalImplementer,
		Assignment: &flow.ConflictFixAssignment{Mode: flow.OriginalImplementerResume, Lineage: a.Lineage}}
	if err := validateCurrentRepair(c, a); err != nil {
		t.Fatal(err)
	}
	c.Assignment.Mode = flow.IsolatedFixer
	if err := validateCurrentRepair(c, a); err == nil {
		t.Fatal("mismatched action could reach reservation release")
	}
	c.Action = flow.ConflictReprepare
	if err := validateCurrentRepair(c, a); err == nil {
		t.Fatal("reprepare with Fix assignment could reach reservation release")
	}
	c.Assignment = nil
	if err := validateCurrentRepair(c, a); err != nil {
		t.Fatal("unassigned reprepare rejected", err)
	}
	c.Action = flow.ConflictOriginalImplementer
	if err := validateCurrentRepair(c, a); err == nil {
		t.Fatal("unassigned Fix could reach reservation release")
	}
}
