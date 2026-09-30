package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// This is test-only trusted composition, not a new scheduler or effect verifier.
func developerLoopBundle() flow.GoalBundle {
	b := flow.GoalBundle{Project: "p", ID: "g", Key: "g", Objective: "parallel reviewed candidates", Graph: flow.GraphRevision{ID: "tasks", Revision: 1}}
	for _, id := range []string{"A", "B"} {
		b.Tasks = append(b.Tasks, developerLoopTask(id))
	}
	d := flow.Task{ID: "D", Key: "D", Objective: "wait for publication", Workflow: flow.WorkflowSpecification{WorkflowRun: "D-workflow", Units: []flow.WorkUnit{{ID: "D-next", Key: "D-next", ExecutorKey: "fixture", Outcomes: []string{"done"}, Policy: developerLoopPolicy()}}, Required: []flow.WorkID{"D-next"}}}
	b.Tasks = append(b.Tasks, d)
	b.Edges = []flow.TaskEdge{{From: "A", To: "D", Kind: flow.RequiresSuccess}, {From: "B", To: "D", Kind: flow.RequiresSuccess}}
	return b
}

func developerLoopPolicy() *flow.RetryPolicy {
	return &flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
}

func developerLoopTask(id string) flow.Task {
	g := flow.WorkflowSpecification{WorkflowRun: id + "-workflow", Development: &flow.DevelopmentWorkflowTemplate{IntegrationGitTargetKey: "local-target", ReviewTriage: &flow.DevelopmentTriagePolicy{ExecutorKey: "fixture", Policy: *developerLoopPolicy()}}}
	seed := flow.WorkUnit{ID: flow.WorkID(id + "-seed"), Key: flow.WorkKey(id + "-seed"), ExecutorKey: "fixture", Outcomes: []string{"done"}, Policy: developerLoopPolicy()}
	for _, p := range []struct{ name, kind string }{{"specification", "task_specification"}, {"workspace", "workspace_receipt"}, {"target", "integration_target"}} {
		seed.Outputs = append(seed.Outputs, flow.Port{Name: p.name, Type: "flow.development." + p.kind})
	}
	g.Units = append(g.Units, seed)
	producers := map[string]flow.WorkID{}
	for _, p := range seed.Outputs {
		producers[p.Name] = seed.ID
	}
	stages := []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish}
	outcomes := []string{"submitted", "finalized", "clean", "gate_passed", "pass"}
	for i, stage := range stages {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.WorkUnit{ID: flow.WorkID(id + "-" + string(stage)), Key: flow.WorkKey(id + "-" + string(stage)), ExecutorKey: "fixture", Policy: developerLoopPolicy(), Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, outcome := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(outcome))
		}
		for _, p := range n.Inputs {
			g.Requirements = append(g.Requirements, flow.WorkDependency{From: producers[p.Name], To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
		for _, p := range n.Outputs {
			producers[p.Name] = n.ID
		}
		if i > 0 {
			g.Requirements = append(g.Requirements, flow.WorkDependency{From: g.Units[len(g.Units)-1].ID, To: n.ID, Kind: flow.OnOutcome, Outcome: outcomes[i-1]})
		}
		g.Units = append(g.Units, n)
		g.Development.Units = append(g.Development.Units, flow.DevelopmentWorkBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: id})
		g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: stage, ExecutorKey: "fixture", Policy: *n.Policy})
	}
	g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: flow.DevelopmentFix, ExecutorKey: "fixture", Policy: *developerLoopPolicy()})
	g.Required = []flow.WorkID{g.Units[len(g.Units)-1].ID}
	return flow.Task{ID: flow.TaskID(id), Key: flow.TaskKey(id), Objective: "implement " + id, Workflow: g}
}

func developerLoopClaim(t *testing.T, r flow.Root, id string) flow.ExecutionRequest {
	t.Helper()
	c, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: id, ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || c.Request == nil {
		t.Fatalf("claim %s: %+v %v", id, c, err)
	}
	return *c.Request
}

func developerLoopResult(t *testing.T, q flow.ExecutionRequest, outcome string, port flow.Port, value any) flow.SettleCommand {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return flow.SettleCommand{Project: q.Project, CommandID: "settle-" + q.RunID, ResultID: "result-" + q.RunID, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Class: "success", Outcome: outcome, EffectState: "settled", ReplayClass: flow.ReplaySideEffectFree, Outputs: []flow.ArtifactOutput{{Port: port.Name, Type: port.Type, Payload: raw, Digest: sha256.Sum256(raw)}}}
}

func developerLoopSettle(t *testing.T, r flow.Root, q flow.ExecutionRequest, outcome string, value any, integration *flow.IntegrationCandidateEvidence) (flow.SettleCommand, flow.DevelopmentExpansionApplication, flow.SettleReceipt) {
	t.Helper()
	m, err := r.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	c := developerLoopResult(t, q, outcome, m.WorkUnit.Outputs[0], value)
	c.ReviewIntegration = integration
	if outcome == string(flow.DevelopmentConflict) {
		c.Outputs[0].Sources = []string{q.Inputs["implementation"].ID, q.Inputs["target"].ID}
	}
	plan, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	a := flow.DevelopmentExpansionApplication{Plan: plan}
	ids := map[flow.DevelopmentStage]flow.WorkID{}
	for _, n := range plan.AddUnits {
		ids[n.Stage] = n.ID
	}
	for _, n := range plan.AddUnits {
		contract, _ := flow.DevelopmentContract(n.Stage)
		producers := map[string]flow.WorkID{"specification": flow.WorkID(string(q.Task) + "-seed"), "assignment": flow.WorkID(string(q.Task) + "-seed"), "target": flow.WorkID(string(q.Task) + "-seed"), "submission": ids[flow.DevelopmentFix], "implementation": ids[flow.DevelopmentFinalize], "preparation": ids[flow.DevelopmentPrepare], "gate": ids[flow.DevelopmentGate], "review": ids[flow.DevelopmentReview]}
		if plan.Triage != "" {
			producers["assignment"] = plan.Triage
		}
		if n.Stage == flow.DevelopmentFix {
			producers["implementation"] = flow.WorkID(string(q.Task) + "-" + string(flow.DevelopmentFinalize))
		}
		for _, p := range contract.Inputs {
			a.Bindings = append(a.Bindings, flow.WorkDependency{From: producers[p.Name], To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
	}
	receipt, err := r.SettleDevelopment(context.Background(), c, a)
	if err != nil {
		t.Fatal(err)
	}
	return c, a, receipt
}

func initializeDeveloperLoop(t *testing.T, s *Store) flow.Root {
	t.Helper()
	r, err := flow.Open(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(context.Background(), flow.RuntimePolicy{LeaseDuration: 5 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	return r
}
