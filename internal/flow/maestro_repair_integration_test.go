package flow_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	maestro "github.com/almightie0214/igor-theora/internal/maestro/incident"
)

func maestroRepairPayload(t *testing.T, s *maestro.ConflictIncidents, n flow.IntegrationConflictNotification) []byte {
	t.Helper()
	item, err := s.Query(context.Background(), n.Project, n.Identity)
	if err != nil {
		t.Fatal(err)
	}
	e := n.Evidence
	p := crew.RepairProposal{Contract: crew.OutputRepairProposal, Summary: "safe reprepare", SourceNotification: n.Identity, ExpectedRevision: item.Command.ExpectedRevision.Revision, Target: n.IntegrationGitTargetKey, Head: e.Head, Implementation: e.ImplementationCommit, MergeBases: e.MergeBases, EvidenceReference: e.Reference.Object, EffectState: e.Effect, Action: crew.RepairReprepare, Rationale: "retry preparation within existing policy"}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertMaestroRepairDecision(t *testing.T, r flow.Root, s *maestro.ConflictIncidents, n flow.IntegrationConflictNotification, receipt flow.ConflictAnalysisReceipt) {
	t.Helper()
	a := maestro.RepairAssessment{Project: n.Project, Goal: n.Goal, Task: n.Task, Notification: n.Identity, Revision: receipt.Revision, Target: n.IntegrationGitTargetKey, Head: n.Evidence.Head, EffectsSettled: true, PolicyReference: "policy/v1", ScopeReference: "scope/v1", AuthorityReference: "authority/v1", BudgetReference: "budget/v1", RemainingRepairs: 1, WithinScope: true, Allowed: []flow.ConflictRepairAction{flow.ConflictReprepare}}
	a.BudgetAvailable = true
	c, err := s.DecideRepair(context.Background(), r, n.Project, n.Identity, a)
	if err != nil || c.Action != flow.ConflictReprepare || c.Assignment != nil || c.Notification != n.Identity || c.ExpectedRevision != receipt.Revision {
		t.Fatal(c, err)
	}
	// Decision alone leaves Flow's parked Publish and Task completion unchanged;
	// the caller verifies this immediately after this assertion using QueryRuntime.
}
