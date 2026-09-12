package bridge

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestBudgetConductorBindingUsesDedicatedCrewSnapshot(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	config := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	worker := crew.ResolveRequest{Project: config.Project, Revision: revision.Revision, ConfigDigest: revision.Digest, Profile: "reviewer"}
	supervisor := worker
	supervisor.Profile = crew.ProfileID(crew.RoleBudgetConductor)
	b := AgentBinding{Crew: worker, BudgetConductor: &supervisor, Budget: studio.BudgetSnapshot{Source: "flow", Allocation: &budgetplan.Policy{Reference: "approved-automatic-policy"}}}
	a := &agentRuntime{root: rt.root}
	if err := a.bindBudgetConductor(ctx, &b); err != nil {
		t.Fatal(err)
	}
	var material crew.SnapshotMaterial
	if err := json.Unmarshal(b.Budget.Supervisor, &material); err != nil {
		t.Fatal(err)
	}
	if material.Role.ID != crew.RoleBudgetConductor || len(material.Tools) != 0 || b.Budget.Allocation.Supervisor == "" {
		t.Fatal(material.Role, material.Tools)
	}
	supervisor.Project = "other-project"
	if err := a.bindBudgetConductor(ctx, &b); err == nil {
		t.Fatal("cross-project supervisor allowed")
	}
	supervisor = worker
	if err := a.bindBudgetConductor(ctx, &b); err == nil {
		t.Fatal("worker substituted for supervisor")
	}
}
