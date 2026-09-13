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
