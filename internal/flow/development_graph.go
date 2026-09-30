package flow

import "reflect"

// DevelopmentWorkflowTemplate pins stage ownership and executor authority in the
// immutable graph. Ordinary nodes may supply context Artifacts. Retired nodes
// remain defined for historical results but cannot become completion leaves.
type DevelopmentWorkflowTemplate struct {
	ReviewTriage *DevelopmentTriagePolicy `json:",omitempty"`
	// IntegrationGitTargetKey is a trusted composition key for the physical repository/ref,
	// shared across Projects and aliases. Every development Graph requires it.
	IntegrationGitTargetKey string
	ConflictAnalysis        *ConflictAnalysisPolicy `json:",omitempty"`
	ConflictRepair          *ConflictRepairPolicy   `json:",omitempty"`
	Units                   []DevelopmentWorkBinding
	Executors               []DevelopmentExecutor
}
type DevelopmentWorkBinding struct {
	ID       WorkID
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

func canonicalDevelopment(d *DevelopmentWorkflowTemplate) *DevelopmentWorkflowTemplate {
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
	return &DevelopmentWorkflowTemplate{ReviewTriage: triage, IntegrationGitTargetKey: d.IntegrationGitTargetKey, ConflictAnalysis: analysis, ConflictRepair: repair, Units: sortValues(d.Units), Executors: sortValues(d.Executors)}
}

func developmentBinding(g WorkflowSpecification, id WorkID) (DevelopmentWorkBinding, bool) {
	if g.Development != nil {
		for _, n := range g.Development.Units {
			if n.ID == id {
				return n, true
			}
		}
	}
	return DevelopmentWorkBinding{}, false
}

func validateDevelopmentGraph(g WorkflowSpecification) error {
	if err := validateConflictAnalysisGraph(g); err != nil {
		return err
	}
	d := g.Development
	if d == nil {
		return nil
	}
	if len(d.Units) == 0 {
		return ErrDevelopmentExpansion
	}
	executors, err := validateDevelopmentExecutors(d.Executors)
	if err != nil {
		return err
	}
	nodes := make(map[WorkID]WorkUnit)
	for _, n := range g.Units {
		nodes[n.ID] = n
	}
	seen := make(map[WorkID]bool)
	for _, binding := range d.Units {
		n, ok := nodes[binding.ID]
		if !ok || seen[n.ID] {
			return ErrDevelopmentExpansion
		}
		seen[n.ID] = true
		if err := validateDevelopmentDefinition(n, binding, executors[binding.Stage]); err != nil {
			return err
		}
	}
	for _, id := range g.Required {
		binding, ok := developmentBinding(g, id)
		if !ok || binding.Stage != DevelopmentPublish || binding.Retired {
			return ErrDevelopmentExpansion
		}
	}
	return validateDevelopmentGraphTopology(g)
}

// Validate the same control-only view used at settlement before any execution
// can start. Artifact edges must not hide non-Publish leaves from the planner.
func validateDevelopmentGraphTopology(g WorkflowSpecification) error {
	if err := validateReviewTriageGraph(g); err != nil {
		return err
	}
	if err := validateIntegrationTopology(g); err != nil {
		return err
	}
	nodes := make(map[WorkID]DevelopmentExpansionWork)
	for _, b := range g.Development.Units {
		state := WorkPending
		if b.Retired {
			state = WorkSkipped
		}
		nodes[b.ID] = DevelopmentExpansionWork{ID: b.ID, Stage: b.Stage, State: state}
	}
	return validateDevelopmentTopology(DevelopmentExpansionSnapshot{Requirements: developmentControlEdges(g), Required: g.Required}, nodes)
}

func developmentControlEdges(g WorkflowSpecification) []WorkDependency {
	var edges []WorkDependency
	for _, edge := range g.Requirements {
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
	for _, stage := range []DevelopmentStage{DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish} {
		if _, ok := executors[stage]; !ok {
			return nil, ErrDevelopmentExpansion
		}
	}
	return executors, nil
}

func validateDevelopmentDefinition(n WorkUnit, b DevelopmentWorkBinding, executor DevelopmentExecutor) error {
	observation := DevelopmentExpansionWork{ID: b.ID, Stage: b.Stage, Round: b.Round, BranchID: b.BranchID, State: WorkPending}
	if err := validateDevelopmentExpansionNode(observation); err != nil {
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

func developmentNodeFor(g WorkflowSpecification, b DevelopmentExpansionWork) WorkUnit {
	contract, _ := DevelopmentContract(b.Stage)
	n := WorkUnit{ID: b.ID, Key: WorkKey(b.ID), Inputs: contract.Inputs, Outputs: contract.Outputs}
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
