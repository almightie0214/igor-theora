package bridge

import "github.com/almightie0214/igor-theora/internal/flow"

const defaultDevelopmentMaxRounds uint32 = 15

// The supported bootstrap development contract. This static definition grants
// no workspace, Tool or publishing authority. Trusted session configuration must
// bind its input/stage executors before the separately approved scope can run.
func authoringDevelopmentGraph(id, target string) flow.ExecutionGraph {
	g := flow.ExecutionGraph{Revision: flow.GraphRevision{ID: flow.GraphID(id + "-execution"), Revision: 1},
		Development: &flow.DevelopmentGraphTemplate{Policy: flow.DevelopmentTemplatePolicy{MaxRounds: defaultDevelopmentMaxRounds}, IntegrationGitTargetKey: target}}
	policy := flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
	g.Development.ConflictAnalysis = &flow.ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "development.conflict-analysis", BudgetReference: "development-conflict-analysis", MaxAnalyses: 3, Retry: policy}
	g.Development.ReviewTriage = &flow.DevelopmentTriagePolicy{ExecutorKey: "development.triage", Policy: policy}
	input := flow.Node{ID: flow.NodeID(id + "-input"), Key: "input", ExecutorKey: "development.input", Policy: &policy, Outcomes: []string{"done"}}
	for _, p := range []struct{ name, kind string }{{"specification", "task_specification"}, {"workspace", "workspace_receipt"}, {"target", "integration_target"}} {
		input.Outputs = append(input.Outputs, flow.Port{Name: p.name, Type: "flow.development." + p.kind})
	}
	g.Nodes = append(g.Nodes, input)
	producers := map[string]flow.NodeID{"specification": input.ID, "workspace": input.ID, "target": input.ID}
	stages := []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish}
	outcomes := []string{"submitted", "finalized", "clean", "gate_passed", "pass"}
	for i, stage := range stages {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.Node{ID: flow.NodeID(id + "-" + string(stage)), Key: flow.NodeKey(stage), ExecutorKey: "development." + string(stage), Policy: &policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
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
			g.Edges = append(g.Edges, flow.Edge{From: flow.NodeID(id + "-" + string(stages[i-1])), To: n.ID, Kind: flow.OnOutcome, Outcome: outcomes[i-1]})
		}
		g.Nodes = append(g.Nodes, n)
		g.Development.Nodes = append(g.Development.Nodes, flow.DevelopmentNodeBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: stage, ExecutorKey: n.ExecutorKey, Policy: policy})
	}
	g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: flow.DevelopmentFix, ExecutorKey: "development.fix", Policy: policy})
	g.CompletionNodes = []flow.NodeID{flow.NodeID(id + "-" + string(flow.DevelopmentPublish))}
	return g
}
