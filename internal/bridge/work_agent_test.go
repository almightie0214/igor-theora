package bridge

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestAssignedCrewRejectsChangedEmployeeRole(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "work")
	c := crewRuntimeFixture(t)
	r, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	request := crew.ResolveRequest{Project: c.Project, Revision: r.Revision, ConfigDigest: r.Digest, Agent: "implementer"}
	if _, err = rt.agents.assignedCrew(ctx, q, request); err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "role-change", r.Revision
	c.Registry.Agents[0].Role = crew.RoleReviewer
	c.Registry.Agents = append(c.Registry.Agents, crew.Agent{ID: "replacement-choice", Role: crew.RoleImplementer})
	r, err = rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	request.Revision, request.ConfigDigest, request.Agent = r.Revision, r.Digest, "replacement-choice"
	if _, err = rt.agents.assignedCrew(ctx, q, request); err == nil {
		t.Fatal("recorded Role contradicted Crew admission")
	}
}

func TestGenericContinuationRestoresExactSessionAfterConfigChange(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	workspace := t.TempDir()
	claim := flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "work", ReplayClass: flow.ReplaySideEffectFree, Resources: map[flow.NodeID]flow.ExecutionResources{"produce": {WritePaths: []string{workspace}}}}
	first, err := rt.root.flow.Claim(ctx, claim)
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	q := *first.Request
	c := crewRuntimeFixture(t)
	r, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: c.Project, Revision: r.Revision, ConfigDigest: r.Digest, Agent: "implementer"}, Execution: studio.ExecutionScope{Workspace: workspace, ScopeDigest: [32]byte{1}}, ContextView: "original", Budget: studio.BudgetSnapshot{Source: "project"}}
	old, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	result := agentResultCommand(q)
	result.Class, result.EffectState, result.Checkpoint = "parked", "settled", []byte("checkpoint")
	if _, err = rt.root.flow.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.flow.ResumeParked(ctx, flow.ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID}); err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "new-model", r.Revision
	c.Routes[0].Model = "new-model"
	c.Registry.Agents = c.Registry.Agents[1:]
	c.Registry.Agents = append(c.Registry.Agents, crew.Agent{ID: "new-choice", Role: crew.RoleImplementer})
	b.Crew.Agent = "new-choice"
	r, err = rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b.Crew.Revision, b.Crew.ConfigDigest = r.Revision, r.Digest
	b.AdmissionError = errors.New("current binding unavailable; retained session remains authorized")
	claim.CommandID = "continued"
	next, err := rt.root.flow.Claim(ctx, claim)
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	m, err := rt.agents.admit(ctx, *next.Request, b)
	if err != nil {
		t.Fatal(err)
	}
	if m.Admission.Lane != old.Admission.Lane || m.Admission.CrewDigest != old.Admission.CrewDigest || m.Admission.Execution != old.Admission.Execution {
		t.Fatal("generic continuation replaced the original session")
	}
}
