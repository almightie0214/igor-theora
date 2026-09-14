package flow

import "reflect"

// DevelopmentGraphTemplate pins stage ownership and executor authority in the
// immutable graph. Ordinary nodes may supply context Artifacts. Retired nodes
// remain defined for historical results but cannot become completion leaves.
type DevelopmentGraphTemplate struct {
	ReviewTriage *DevelopmentTriagePolicy `json:",omitempty"`
	// IntegrationGitTargetKey is a trusted composition key for the physical repository/ref,
	// shared across Projects and aliases. Empty retains the non-publishing B5 path.
	IntegrationGitTargetKey string                  `json:",omitempty"`
	ConflictAnalysis        *ConflictAnalysisPolicy `json:",omitempty"`
	ConflictRepair          *ConflictRepairPolicy   `json:",omitempty"`
	Policy                  DevelopmentTemplatePolicy
	Nodes                   []DevelopmentNodeBinding
	Executors               []DevelopmentExecutor
}
type DevelopmentNodeBinding struct {
	ID       NodeID
	Stage    DevelopmentStage
	Round    uint32
	BranchID string
	Retired  bool
}
type DevelopmentExecutor struct {
	Stage       DevelopmentStage
	ExecutorKey string
	Policy      RetryPolicy
}

func canonicalDevelopment(d *DevelopmentGraphTemplate) *DevelopmentGraphTemplate {
	if d == nil {
		return nil
	}
	var analysis *ConflictAnalysisPolicy
	if d.ConflictAnalysis != nil {
		p := *d.ConflictAnalysis
		analysis = &p
	}
	var repair *ConflictRepairPolicy
	if d.ConflictRepair != nil {
		p := *d.ConflictRepair
		p.Allowed = sortValues(p.Allowed)
		repair = &p
	}
	var triage *DevelopmentTriagePolicy
	if d.ReviewTriage != nil {
		p := *d.ReviewTriage
		triage = &p
	}
	return &DevelopmentGraphTemplate{ReviewTriage: triage, IntegrationGitTargetKey: d.IntegrationGitTargetKey, ConflictAnalysis: analysis, ConflictRepair: repair, Policy: d.Policy, Nodes: sortValues(d.Nodes), Executors: sortValues(d.Executors)}
}

func developmentBinding(g ExecutionGraph, id NodeID) (DevelopmentNodeBinding, bool) {
	if g.Development != nil {
		for _, n := range g.Development.Nodes {
			if n.ID == id {
				return n, true
			}
		}
	}
	return DevelopmentNodeBinding{}, false
}

func validateDevelopmentGraph(g ExecutionGraph) error {
	if err := validateConflictAnalysisGraph(g); err != nil {
		return err
	}
	d := g.Development
	if d == nil {
		return nil
	}
	if d.Policy.MaxRounds == 0 || len(d.Nodes) == 0 {
		return ErrDevelopmentExpansion
	}
	executors, err := validateDevelopmentExecutors(d.Executors)
	if err != nil {
		return err
	}
	nodes := make(map[NodeID]Node)
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	seen := make(map[NodeID]bool)
	for _, binding := range d.Nodes {
		n, ok := nodes[binding.ID]
		if !ok || seen[n.ID] {
			return ErrDevelopmentExpansion
		}
		seen[n.ID] = true
		if err := validateDevelopmentDefinition(n, binding, d.Policy, executors[binding.Stage]); err != nil {
			return err
		}
	}
	for _, id := range g.CompletionNodes {
		binding, ok := developmentBinding(g, id)
		if !ok || binding.Stage != DevelopmentPublish || binding.Retired {
			return ErrDevelopmentExpansion
		}
	}
	return validateDevelopmentGraphTopology(g)
}

// Validate the same control-only view used at settlement before any execution
// can start. Artifact edges must not hide non-Publish leaves from the planner.
func validateDevelopmentGraphTopology(g ExecutionGraph) error {
	if err := validateReviewTriageGraph(g); err != nil {
		return err
	}
	if err := validateIntegrationTopology(g); err != nil {
		return err
	}
	nodes := make(map[NodeID]DevelopmentExpansionNode)
	for _, b := range g.Development.Nodes {
		state := NodePending
		if b.Retired {
			state = NodeSkipped
		}
		nodes[b.ID] = DevelopmentExpansionNode{ID: b.ID, Stage: b.Stage, State: state}
	}
	return validateDevelopmentTopology(DevelopmentExpansionSnapshot{Edges: developmentControlEdges(g), CompletionNodes: g.CompletionNodes}, nodes)
}

func developmentControlEdges(g ExecutionGraph) []Edge {
	var edges []Edge
	for _, edge := range g.Edges {
		_, from := developmentBinding(g, edge.From)
		_, to := developmentBinding(g, edge.To)
		if from && to && edge.Kind != Consumes {
			edges = append(edges, edge)
		}
	}
	return edges
}

func validateDevelopmentExecutors(values []DevelopmentExecutor) (map[DevelopmentStage]DevelopmentExecutor, error) {
	executors := make(map[DevelopmentStage]DevelopmentExecutor)
	for _, e := range values {
		if _, err := DevelopmentContract(e.Stage); err != nil {
			return nil, err
		}
		if _, exists := executors[e.Stage]; exists || blank(e.ExecutorKey) {
			return nil, ErrDevelopmentExpansion
		}
		if err := validatePolicy(&e.Policy, "development.executor"); err != nil {
			return nil, err
		}
		executors[e.Stage] = e
	}
	for _, stage := range []DevelopmentStage{DevelopmentFix, DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish} {
		if _, ok := executors[stage]; !ok {
			return nil, ErrDevelopmentExpansion
		}
	}
	return executors, nil
}

func validateDevelopmentDefinition(n Node, b DevelopmentNodeBinding, p DevelopmentTemplatePolicy, executor DevelopmentExecutor) error {
	observation := DevelopmentExpansionNode{ID: b.ID, Stage: b.Stage, Round: b.Round, BranchID: b.BranchID, State: NodePending}
	if err := validateDevelopmentExpansionNode(observation, p.MaxRounds); err != nil {
		return err
	}
	contract, err := DevelopmentContract(b.Stage)
	if err != nil {
		return err
	}
	if n.PrerequisiteContinuation != nil {
		if b.Stage != DevelopmentImplement {
			return ErrPrerequisite
		}
		contract.Inputs = append(contract.Inputs, developmentPort("prerequisite", "implementation"))
	}
	if n.ConflictRepair != nil && b.Stage == DevelopmentFix {
		contract.Inputs[0] = Port{Name: "assignment", Type: "repair_proposal", Version: 1}
	}
	var outcomes []string
	for _, o := range contract.Outcomes {
		outcomes = append(outcomes, string(o))
	}
	if n.ExecutorKey != executor.ExecutorKey || n.Policy == nil || *n.Policy != executor.Policy {
		return ErrDevelopmentExpansion
	}
	if !reflect.DeepEqual(sortValues(n.Inputs), sortValues(contract.Inputs)) || !reflect.DeepEqual(sortValues(n.Outputs), sortValues(contract.Outputs)) || !reflect.DeepEqual(sortValues(n.Outcomes), sortValues(outcomes)) {
		return ErrDevelopmentContract
	}
	return nil
}

func developmentNodeFor(g ExecutionGraph, b DevelopmentExpansionNode) Node {
	contract, _ := DevelopmentContract(b.Stage)
	n := Node{ID: b.ID, Key: NodeKey(b.ID), Inputs: contract.Inputs, Outputs: contract.Outputs}
	for _, outcome := range contract.Outcomes {
		n.Outcomes = append(n.Outcomes, string(outcome))
	}
	for _, executor := range g.Development.Executors {
		if executor.Stage == b.Stage {
			policy := executor.Policy
			n.ExecutorKey, n.Policy = executor.ExecutorKey, &policy
		}
	}
	return n
}
