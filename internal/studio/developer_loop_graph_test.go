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
	d := flow.Task{ID: "D", Key: "D", Objective: "wait for publication", Graph: flow.ExecutionGraph{Revision: flow.GraphRevision{ID: "D-graph", Revision: 1}, Nodes: []flow.Node{{ID: "D-next", Key: "D-next", ExecutorKey: "fixture", Outcomes: []string{"done"}, Policy: developerLoopPolicy()}}, CompletionNodes: []flow.NodeID{"D-next"}}}
	b.Tasks = append(b.Tasks, d)
	b.Edges = []flow.TaskEdge{{From: "A", To: "D", Kind: flow.RequiresSuccess}, {From: "B", To: "D", Kind: flow.RequiresSuccess}}
	return b
}

func developerLoopPolicy() *flow.RetryPolicy {
	return &flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
}

func developerLoopTask(id string) flow.Task {
	g := flow.ExecutionGraph{Revision: flow.GraphRevision{ID: flow.GraphID(id + "-graph"), Revision: 1}, Development: &flow.DevelopmentGraphTemplate{Policy: flow.DevelopmentTemplatePolicy{MaxRounds: 3}, IntegrationGitTargetKey: "local-target", ReviewTriage: &flow.DevelopmentTriagePolicy{ExecutorKey: "fixture", Policy: *developerLoopPolicy()}}}
	seed := flow.Node{ID: flow.NodeID(id + "-seed"), Key: flow.NodeKey(id + "-seed"), ExecutorKey: "fixture", Outcomes: []string{"done"}, Policy: developerLoopPolicy()}
	for _, p := range []struct{ name, kind string }{{"specification", "task_specification"}, {"workspace", "workspace_receipt"}, {"target", "integration_target"}} {
		seed.Outputs = append(seed.Outputs, flow.Port{Name: p.name, Type: "flow.development." + p.kind})
	}
	g.Nodes = append(g.Nodes, seed)
	producers := map[string]flow.NodeID{}
	for _, p := range seed.Outputs {
		producers[p.Name] = seed.ID
	}
	stages := []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish}
	outcomes := []string{"submitted", "finalized", "clean", "gate_passed", "pass"}
	for i, stage := range stages {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.Node{ID: flow.NodeID(id + "-" + string(stage)), Key: flow.NodeKey(id + "-" + string(stage)), ExecutorKey: "fixture", Policy: developerLoopPolicy(), Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, outcome := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(outcome))
		}
		for _, p := range n.Inputs {
			g.Edges = append(g.Edges, flow.Edge{From: producers[p.Name], To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
		for _, p := range n.Outputs {
			producers[p.Name] = n.ID
		}
		if i > 0 {
			g.Edges = append(g.Edges, flow.Edge{From: g.Nodes[len(g.Nodes)-1].ID, To: n.ID, Kind: flow.OnOutcome, Outcome: outcomes[i-1]})
		}
		g.Nodes = append(g.Nodes, n)
		g.Development.Nodes = append(g.Development.Nodes, flow.DevelopmentNodeBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: id})
		g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: stage, ExecutorKey: "fixture", Policy: *n.Policy})
	}
	g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: flow.DevelopmentFix, ExecutorKey: "fixture", Policy: *developerLoopPolicy()})
	g.CompletionNodes = []flow.NodeID{g.Nodes[len(g.Nodes)-1].ID}
	return flow.Task{ID: flow.TaskID(id), Key: flow.TaskKey(id), Objective: "implement " + id, Graph: g}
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
	c := developerLoopResult(t, q, outcome, m.Node.Outputs[0], value)
	c.ReviewIntegration = integration
	if outcome == string(flow.DevelopmentConflict) {
		c.Outputs[0].Sources = []string{q.Inputs["implementation"].ID, q.Inputs["target"].ID}
	}
	plan, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	a := flow.DevelopmentExpansionApplication{Plan: plan}
	ids := map[flow.DevelopmentStage]flow.NodeID{}
	for _, n := range plan.AddNodes {
		ids[n.Stage] = n.ID
	}
	for _, n := range plan.AddNodes {
		contract, _ := flow.DevelopmentContract(n.Stage)
		producers := map[string]flow.NodeID{"specification": flow.NodeID(string(q.Task) + "-seed"), "assignment": flow.NodeID(string(q.Task) + "-seed"), "target": flow.NodeID(string(q.Task) + "-seed"), "submission": ids[flow.DevelopmentFix], "implementation": ids[flow.DevelopmentFinalize], "preparation": ids[flow.DevelopmentPrepare], "gate": ids[flow.DevelopmentGate], "review": ids[flow.DevelopmentReview]}
		if plan.Triage != "" {
			producers["assignment"] = plan.Triage
		}
		if n.Stage == flow.DevelopmentFix {
			producers["implementation"] = flow.NodeID(string(q.Task) + "-" + string(flow.DevelopmentFinalize))
		}
		for _, p := range contract.Inputs {
			a.Bindings = append(a.Bindings, flow.Edge{From: producers[p.Name], To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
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
	if err = r.Initialize(context.Background(), flow.RuntimePolicy{Capacity: 2, LeaseDuration: 5 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	return r
}
