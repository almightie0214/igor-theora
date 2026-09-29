package bridge

import "github.com/almightie0214/igor-theora/internal/flow"

// The supported bootstrap development contract. This static definition grants
// no workspace, Tool or publishing authority. Trusted session configuration must
// bind its input/stage executors before the separately approved scope can run.
func authoringDevelopmentWorkflow(id, target string) flow.WorkflowSpecification {
	g := flow.WorkflowSpecification{Development: &flow.DevelopmentWorkflowTemplate{IntegrationGitTargetKey: target}}
	policy := flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
	g.Development.ConflictAnalysis = &flow.ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "development.conflict-analysis", BudgetReference: "development-conflict-analysis", MaxAnalyses: 3, Retry: policy}
	g.Development.ReviewTriage = &flow.DevelopmentTriagePolicy{ExecutorKey: "development.triage", Policy: policy}
	input := flow.WorkUnit{ID: flow.WorkID(id + "-input"), Key: "input", ExecutorKey: "development.input", Policy: &policy, Outcomes: []string{"done"}}
	for _, p := range []struct{ name, kind string }{{"specification", "task_specification"}, {"workspace", "workspace_receipt"}, {"target", "integration_target"}} {
		input.Outputs = append(input.Outputs, flow.Port{Name: p.name, Type: "flow.development." + p.kind})
	}
	g.Units = append(g.Units, input)
	producers := map[string]flow.WorkID{"specification": input.ID, "workspace": input.ID, "target": input.ID}
	stages := []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish}
	outcomes := []string{"submitted", "finalized", "clean", "gate_passed", "pass"}
	for i, stage := range stages {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.WorkUnit{ID: flow.WorkID(id + "-" + string(stage)), Key: flow.WorkKey(stage), ExecutorKey: "development." + string(stage), Policy: &policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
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
			g.Requirements = append(g.Requirements, flow.WorkDependency{From: flow.WorkID(id + "-" + string(stages[i-1])), To: n.ID, Kind: flow.OnOutcome, Outcome: outcomes[i-1]})
		}
		g.Units = append(g.Units, n)
		g.Development.Units = append(g.Development.Units, flow.DevelopmentWorkBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: stage, ExecutorKey: n.ExecutorKey, Policy: policy})
	}
	g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: flow.DevelopmentFix, ExecutorKey: "development.fix", Policy: policy})
	g.Required = []flow.WorkID{flow.WorkID(id + "-" + string(flow.DevelopmentPublish))}
	return g
}
