package flow

import "sort"

// EvaluateEdge is pure. A succeeded producer with missing output is corruption,
// not a dependency that can eventually become ready.
func EvaluateEdge(e Edge, source NodeSnapshot) (EdgeDecision, error) {
	r := DecisionReason{SourceNode: e.From, Edge: e}
	if !nodeTerminal(source.State) {
		r.Code = "waiting_dependency"
		return EdgeDecision{EdgeWaiting, r}, nil
	}
	if e.Kind == RequiresTerminal || e.Kind == OrdersAfter {
		return EdgeDecision{State: EdgeSatisfied, Reason: r}, nil
	}
	if source.State != NodeSucceeded {
		r.Code = "upstream_failed"
		if source.State == NodeSkipped {
			r.Code = "upstream_skipped"
		}
		return EdgeDecision{EdgeImpossible, r}, nil
	}
	switch e.Kind {
	case RequiresSuccess:
	case OnOutcome:
		if source.Outcome != e.Outcome {
			r.Code = "branch_not_selected"
			return EdgeDecision{EdgeImpossible, r}, nil
		}
	case Consumes:
		a, ok := source.Outputs[e.Output]
		if !ok || a.ID == "" || source.AcceptedRun == "" || a.ProducerRun != source.AcceptedRun {
			return EdgeDecision{}, &IntegrityError{e.From, "missing output from accepted Run"}
		}
	default:
		return EdgeDecision{}, &IntegrityError{e.From, "unknown edge kind"}
	}
	return EdgeDecision{State: EdgeSatisfied, Reason: r}, nil
}

func incomingDecision(g ExecutionGraph, n Node, s map[NodeID]NodeSnapshot, project ProjectKey) (NodeDecision, error) {
	d := NodeDecision{Node: n.ID, State: s[n.ID].State, Inputs: make(map[string]ArtifactBinding)}
	impossible := false
	for _, e := range g.Edges {
		if e.To != n.ID {
			continue
		}
		v, err := EvaluateEdge(e, s[e.From])
		if err != nil {
			return d, err
		}
		if v.State != EdgeSatisfied {
			d.Reasons = append(d.Reasons, v.Reason)
		}
		if v.State == EdgeImpossible {
			impossible = true
		}
		if v.State == EdgeSatisfied && e.Kind == Consumes {
			a := s[e.From].Outputs[e.Output]
			if err := validateInputArtifact(n, e, a, project); err != nil {
				return d, err
			}
			d.Inputs[e.Input] = a
		}
	}
	sortReasons(d.Reasons)
	if impossible && d.State == NodePending {
		d.State = NodeSkipped
	}
	return d, nil
}
func validateInputArtifact(n Node, e Edge, a ArtifactBinding, p ProjectKey) error {
	for _, port := range n.Inputs {
		if port.Name == e.Input && a.Project == p && a.Type == port.Type && a.Version == port.Version {
			return nil
		}
	}
	return &IntegrityError{e.From, "accepted Artifact scope or port mismatch"}
}
func sortReasons(r []DecisionReason) {
	sort.Slice(r, func(i, j int) bool {
		a, b := r[i], r[j]
		if a.SourceTask != b.SourceTask {
			return a.SourceTask < b.SourceTask
		}
		if a.SourceNode != b.SourceNode {
			return a.SourceNode < b.SourceNode
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.Edge.Kind != b.Edge.Kind {
			return a.Edge.Kind < b.Edge.Kind
		}
		if a.Edge.Output != b.Edge.Output {
			return a.Edge.Output < b.Edge.Output
		}
		return a.Edge.Input < b.Edge.Input
	})
}

// Stable Kahn order ensures skip propagation reaches a fixed point in one pass.
func orderedNodes(g ExecutionGraph) []Node {
	left := append([]Node(nil), g.Nodes...)
	sort.Slice(left, func(i, j int) bool { return left[i].Key < left[j].Key })
	done := make(map[NodeID]bool)
	result := make([]Node, 0, len(left))
	for len(left) > 0 {
		for i, n := range left {
			if hasUnvisitedSource(g.Edges, n.ID, done) {
				continue
			}
			result = append(result, n)
			done[n.ID] = true
			left = append(left[:i], left[i+1:]...)
			break
		}
	}
	return result
}
func hasUnvisitedSource(edges []Edge, id NodeID, done map[NodeID]bool) bool {
	for _, e := range edges {
		if e.To == id && !done[e.From] {
			return true
		}
	}
	return false
}
