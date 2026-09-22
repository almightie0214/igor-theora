package flow

import "reflect"

func validateDevelopmentExpansion(r DevelopmentExpansionRequest) (map[NodeID]DevelopmentExpansionNode, error) {
	if err := validateUTF8Value(reflect.ValueOf(r), "expansion"); err != nil {
		return nil, err
	}
	g := r.Graph
	if err := validateDevelopmentRevision(g); err != nil {
		return nil, err
	}
	if blank(string(r.Result.Project)) {
		return nil, ErrDevelopmentExpansion
	}
	if err := validateResultIdentity(r.Result); err != nil {
		return nil, err
	}
	nodes := make(map[NodeID]DevelopmentExpansionNode)
	for _, n := range g.Nodes {
		if _, exists := nodes[n.ID]; exists {
			return nil, ErrDevelopmentExpansion
		}
		if err := validateDevelopmentExpansionNode(n, g.Template.MaxRounds); err != nil {
			return nil, err
		}
		nodes[n.ID] = n
	}
	source, ok := nodes[r.Source]
	if !ok || source.RunID != r.Result.RunID {
		return nil, ErrDevelopmentExpansion
	}
	if source.State != NodeRunning && source.State != NodeSucceeded {
		return nil, ErrDevelopmentExpansion
	}
	if err := validateDevelopmentTopology(g, nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

func validateDevelopmentRevision(g DevelopmentExpansionSnapshot) error {
	if blank(string(g.Revision.ID)) || g.Revision.Revision == 0 || g.Revision.Revision == ^uint64(0) {
		return ErrDevelopmentExpansion
	}
	if g.Template.MaxRounds == 0 {
		return ErrDevelopmentExpansion
	}
	return nil
}

func validateDevelopmentExpansionNode(n DevelopmentExpansionNode, maxRounds uint32) error {
	if blank(string(n.ID)) || n.Round == 0 || n.Round > maxRounds || blank(n.BranchID) {
		return ErrDevelopmentExpansion
	}
	if _, err := DevelopmentContract(n.Stage); err != nil {
		return err
	}
	switch n.State {
	case NodePending, NodeRunning, NodeParked, NodeSucceeded, NodeFailed, NodeSkipped:
	default:
		return ErrDevelopmentExpansion
	}
	return nil
}

func validateDevelopmentTopology(g DevelopmentExpansionSnapshot, nodes map[NodeID]DevelopmentExpansionNode) error {
	arcs := make(map[NodeID][]NodeID)
	seen := make(map[Edge]bool)
	for _, e := range g.Edges {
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
	return validateDevelopmentLeaves(g.CompletionNodes, arcs, nodes)
}

func validateDevelopmentLeaves(completion []NodeID, arcs map[NodeID][]NodeID, nodes map[NodeID]DevelopmentExpansionNode) error {
	if len(completion) == 0 {
		return ErrDevelopmentExpansion
	}
	leaves := make(map[NodeID]bool)
	for _, id := range completion {
		n, exists := nodes[id]
		if !exists || leaves[id] || len(arcs[id]) != 0 || n.Stage != DevelopmentPublish {
			return ErrDevelopmentExpansion
		}
		leaves[id] = true
	}
	// Only retired leaves may be absent from the active completion contract.
	for id, n := range nodes {
		if len(arcs[id]) == 0 && !leaves[id] && n.State != NodeSkipped {
			return ErrDevelopmentExpansion
		}
	}
	return nil
}

func validateDevelopmentControlEdge(e Edge, stage DevelopmentStage) error {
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
func developmentFinalizerSuccessor(g DevelopmentExpansionSnapshot, nodes map[NodeID]DevelopmentExpansionNode, source DevelopmentExpansionNode) bool {
	for _, e := range g.Edges {
		if e.From != source.ID || e.Kind != OnOutcome || e.Outcome != string(DevelopmentSubmitted) {
			continue
		}
		n := nodes[e.To]
		if n.Stage == DevelopmentFinalize && n.BranchID == source.BranchID && n.Round == source.Round && n.State == NodePending && n.EffectState == "settled" {
			return true
		}
	}
	return false
}

// The replacement closure must be exclusively source-owned. An incoming sibling
// dependency means a shared AND branch: replacing it would silently change that
// sibling's contract. No state inference from missing effect observations is safe.
func developmentReplacement(g DevelopmentExpansionSnapshot, nodes map[NodeID]DevelopmentExpansionNode, source NodeID) ([]NodeID, error) {
	arcs := make(map[NodeID][]NodeID)
	for _, e := range g.Edges {
		arcs[e.From] = append(arcs[e.From], e.To)
	}
	replaced := make(map[NodeID]bool)
	queue := append([]NodeID{}, arcs[source]...)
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
	for _, e := range g.Edges {
		if replaced[e.To] && e.From != source && !replaced[e.From] {
			return nil, ErrDevelopmentExpansion
		}
	}
	var ids []NodeID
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
func replaceableDevelopmentState(state NodeState) bool {
	return state == NodePending || state == NodeParked || state == NodeSkipped
}

// Check generated IDs as well as the input DAG: a replay must use its durable
// receipt, not append an already-installed round a second time.
func validateDevelopmentDelta(g DevelopmentExpansionSnapshot, p DevelopmentExpansionPlan) error {
	nodes := make(map[NodeID]DevelopmentExpansionNode)
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	for _, n := range p.AddNodes {
		if _, exists := nodes[n.ID]; exists {
			return ErrDevelopmentExpansion
		}
		nodes[n.ID] = n
	}
	for _, id := range p.ReplaceNodes {
		n := nodes[id]
		n.State = NodeSkipped
		nodes[id] = n
	}
	g.Nodes = nil
	g.Edges = append(append([]Edge{}, g.Edges...), p.AddEdges...)
	g.CompletionNodes = p.CompletionNodes
	return validateDevelopmentTopology(g, nodes)
}
