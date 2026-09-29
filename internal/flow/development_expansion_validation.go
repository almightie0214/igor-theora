package flow

import "reflect"

func validateDevelopmentExpansion(r DevelopmentExpansionRequest) (map[WorkID]DevelopmentExpansionWork, error) {
	if err := validateUTF8Value(reflect.ValueOf(r), "expansion"); err != nil {
		return nil, err
	}
	g := r.Workflow
	if err := validateDevelopmentWorkflow(g); err != nil {
		return nil, err
	}
	if blank(string(r.Result.Project)) {
		return nil, ErrDevelopmentExpansion
	}
	if err := validateResultIdentity(r.Result); err != nil {
		return nil, err
	}
	nodes := make(map[WorkID]DevelopmentExpansionWork)
	for _, n := range g.Units {
		if _, exists := nodes[n.ID]; exists {
			return nil, ErrDevelopmentExpansion
		}
		if err := validateDevelopmentExpansionNode(n); err != nil {
			return nil, err
		}
		nodes[n.ID] = n
	}
	source, ok := nodes[r.Source]
	if !ok || source.RunID != r.Result.RunID {
		return nil, ErrDevelopmentExpansion
	}
	if source.State != WorkRunning && source.State != WorkSucceeded {
		return nil, ErrDevelopmentExpansion
	}
	if err := validateDevelopmentTopology(g, nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

func validateDevelopmentWorkflow(g DevelopmentExpansionSnapshot) error {
	if blank(g.WorkflowRun) {
		return ErrDevelopmentExpansion
	}
	return nil
}

func validateDevelopmentExpansionNode(n DevelopmentExpansionWork) error {
	if blank(string(n.ID)) || n.Round == 0 || blank(n.BranchID) {
		return ErrDevelopmentExpansion
	}
	if _, err := DevelopmentContract(n.Stage); err != nil {
		return err
	}
	switch n.State {
	case WorkPending, WorkRunning, WorkParked, WorkSucceeded, WorkFailed, WorkSkipped:
	default:
		return ErrDevelopmentExpansion
	}
	return nil
}

func validateDevelopmentTopology(g DevelopmentExpansionSnapshot, nodes map[WorkID]DevelopmentExpansionWork) error {
	arcs := make(map[WorkID][]WorkID)
	seen := make(map[WorkDependency]bool)
	for _, e := range g.Requirements {
		from, hasFrom := nodes[e.From]
		_, hasTo := nodes[e.To]
		if !hasFrom || !hasTo || seen[e] || e.Input != "" || e.Output != "" {
			return ErrDevelopmentExpansion
		}
		if err := validateDevelopmentControlEdge(e, from.Stage); err != nil {
			return err
		}
		seen[e] = true
		arcs[e.From] = append(arcs[e.From], e.To)
	}
	if hasCycle(arcs) {
		return invalid(CycleDetected, "expansion.edges", "execution graph must be acyclic")
	}
	return validateDevelopmentLeaves(g.Required, arcs, nodes)
}

func validateDevelopmentLeaves(completion []WorkID, arcs map[WorkID][]WorkID, nodes map[WorkID]DevelopmentExpansionWork) error {
	if len(completion) == 0 {
		return ErrDevelopmentExpansion
	}
	leaves := make(map[WorkID]bool)
	for _, id := range completion {
		n, exists := nodes[id]
		if !exists || leaves[id] || len(arcs[id]) != 0 || n.Stage != DevelopmentPublish {
			return ErrDevelopmentExpansion
		}
		leaves[id] = true
	}
	// Only retired leaves may be absent from the active completion contract.
	for id, n := range nodes {
		if len(arcs[id]) == 0 && !leaves[id] && n.State != WorkSkipped {
			return ErrDevelopmentExpansion
		}
	}
	return nil
}

func validateDevelopmentControlEdge(e WorkDependency, stage DevelopmentStage) error {
	switch e.Kind {
	case RequiresSuccess, RequiresTerminal, OrdersAfter:
		if e.Outcome == "" {
			return nil
		}
	case OnOutcome:
		contract, err := DevelopmentContract(stage)
		if err != nil {
			return err
		}
		for _, outcome := range contract.Outcomes {
			if e.Outcome == string(outcome) {
				return nil
			}
		}
	}
	return ErrDevelopmentExpansion
}

// A valid model submission needs no new expansion when its same-branch round
// already has a pending, settled finalizer behind the typed submission edge. This is only a
// semantic continuation; other incoming AND dependencies still gate admission.
func developmentFinalizerSuccessor(g DevelopmentExpansionSnapshot, nodes map[WorkID]DevelopmentExpansionWork, source DevelopmentExpansionWork) bool {
	for _, e := range g.Requirements {
		if e.From != source.ID || e.Kind != OnOutcome || e.Outcome != string(DevelopmentSubmitted) {
			continue
		}
		n := nodes[e.To]
		if n.Stage == DevelopmentFinalize && n.BranchID == source.BranchID && n.Round == source.Round && n.State == WorkPending && n.EffectState == "settled" {
			return true
		}
	}
	return false
}

// The replacement closure must be exclusively source-owned. An incoming sibling
// dependency means a shared AND branch: replacing it would silently change that
// sibling's contract. No state inference from missing effect observations is safe.
func developmentReplacement(g DevelopmentExpansionSnapshot, nodes map[WorkID]DevelopmentExpansionWork, source WorkID) ([]WorkID, error) {
	arcs := make(map[WorkID][]WorkID)
	for _, e := range g.Requirements {
		arcs[e.From] = append(arcs[e.From], e.To)
	}
	replaced := make(map[WorkID]bool)
	queue := append([]WorkID{}, arcs[source]...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if replaced[id] {
			continue
		}
		n := nodes[id]
		if n.BranchID != nodes[source].BranchID || n.Round != nodes[source].Round || n.EffectState != "settled" {
			return nil, ErrDevelopmentExpansion
		}
		if !replaceableDevelopmentState(n.State) {
			return nil, ErrDevelopmentExpansion
		}
		replaced[id] = true
		queue = append(queue, arcs[id]...)
	}
	for _, e := range g.Requirements {
		if replaced[e.To] && e.From != source && !replaced[e.From] {
			return nil, ErrDevelopmentExpansion
		}
	}
	var ids []WorkID
	for id := range replaced {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, ErrDevelopmentExpansion
	}
	return sortValues(ids), nil
}

// A two-step correction leaves the old not-taken integration path skipped
// while its deterministic triage produces the assignment. Those settled
// descendants are still the exact closure the accepted assignment replaces.
func replaceableDevelopmentState(state WorkState) bool {
	return state == WorkPending || state == WorkParked || state == WorkSkipped
}

// Check generated IDs as well as the input DAG: a replay must use its durable
// receipt, not append an already-installed round a second time.
func validateDevelopmentDelta(g DevelopmentExpansionSnapshot, p DevelopmentExpansionPlan) error {
	nodes := make(map[WorkID]DevelopmentExpansionWork)
	for _, n := range g.Units {
		nodes[n.ID] = n
	}
	for _, n := range p.AddUnits {
		if _, exists := nodes[n.ID]; exists {
			return ErrDevelopmentExpansion
		}
		nodes[n.ID] = n
	}
	for _, id := range p.ReplaceUnits {
		n := nodes[id]
		n.State = WorkSkipped
		nodes[id] = n
	}
	g.Units = nil
	g.Requirements = append(append([]WorkDependency{}, g.Requirements...), p.AddEdges...)
	g.Required = p.Required
	return validateDevelopmentTopology(g, nodes)
}
