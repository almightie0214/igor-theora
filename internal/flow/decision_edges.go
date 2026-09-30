package flow

import "sort"

// EvaluateEdge is pure. A succeeded producer with missing output is corruption,
// not a dependency that can eventually become ready.
func EvaluateEdge(e WorkDependency, source WorkSnapshot) (EdgeDecision, error) {
	r := DecisionReason{SourceWork: e.From, WorkDependency: e}
	if !nodeTerminal(source.State) {
		r.Code = "waiting_dependency"
		return EdgeDecision{EdgeWaiting, r}, nil
	}
	if e.Kind == RequiresTerminal || e.Kind == OrdersAfter {
		return EdgeDecision{State: EdgeSatisfied, Reason: r}, nil
	}
	if source.State != WorkSucceeded {
		r.Code = "upstream_failed"
		if source.State == WorkSkipped {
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

func incomingDecision(g WorkflowSpecification, n WorkUnit, s map[WorkID]WorkSnapshot, project ProjectKey) (WorkDecision, error) {
	d := WorkDecision{WorkUnit: n.ID, State: s[n.ID].State, Inputs: make(map[string]ArtifactBinding)}
	impossible := false
	for _, e := range g.Requirements {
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
	if impossible && d.State == WorkPending {
		d.State = WorkSkipped
	}
	return d, nil
}
func validateInputArtifact(n WorkUnit, e WorkDependency, a ArtifactBinding, p ProjectKey) error {
	for _, port := range n.Inputs {
		if port.Name == e.Input && a.Project == p && a.Type == port.Type {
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
		if a.SourceWork != b.SourceWork {
			return a.SourceWork < b.SourceWork
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.WorkDependency.Kind != b.WorkDependency.Kind {
			return a.WorkDependency.Kind < b.WorkDependency.Kind
		}
		if a.WorkDependency.Output != b.WorkDependency.Output {
			return a.WorkDependency.Output < b.WorkDependency.Output
		}
		return a.WorkDependency.Input < b.WorkDependency.Input
	})
}

// Stable Kahn order ensures skip propagation reaches a fixed point in one pass.
func orderedNodes(g WorkflowSpecification) []WorkUnit {
	left := append([]WorkUnit(nil), g.Units...)
	sort.Slice(left, func(i, j int) bool { return left[i].Key < left[j].Key })
	done := make(map[WorkID]bool)
	result := make([]WorkUnit, 0, len(left))
	for len(left) > 0 {
		for i, n := range left {
			if hasUnvisitedSource(g.Requirements, n.ID, done) {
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
func hasUnvisitedSource(edges []WorkDependency, id WorkID, done map[WorkID]bool) bool {
	for _, e := range edges {
		if e.To == id && !done[e.From] {
			return true
		}
	}
	return false
}
