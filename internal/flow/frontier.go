package flow

import "sort"

// DecideFrontier returns proposed projections, not execution authority. Claim must
// re-evaluate against its own transaction snapshot. No input maps are mutated.
func DecideFrontier(project ProjectKey, goal GoalID, s DecisionSnapshot, o DecisionObservation) (FrontierDecision, error) {
	d := FrontierDecision{Nodes: make(map[NodeID]NodeDecision), Tasks: make(map[TaskID]TaskState)}
	if goal != s.Bundle.ID {
		return d, invalid(InvalidScope, "goal", "goal mismatch")
	}
	if err := ValidateBundle(project, s.Bundle); err != nil {
		return d, err
	}
	if err := validateObservation(o); err != nil {
		return d, err
	}
	nodes, err := copyNodeSnapshot(s)
	if err != nil {
		return d, err
	}
	for _, t := range orderedTasks(s.Bundle) {
		reasons := taskDependencies(s.Bundle.Edges, t.ID, d.Tasks)
		if err := decideTaskNodes(t, reasons, nodes, o, project, &d); err != nil {
			return FrontierDecision{}, err
		}
		d.Tasks[t.ID] = completeTask(t, reasons, nodes, d.Nodes)
	}
	d.Goal = completeGoal(d.Tasks)
	for _, t := range sortedReadyTasks(s.Bundle.Tasks) {
		ns := append([]Node(nil), t.Graph.Nodes...)
		sort.Slice(ns, func(i, j int) bool { return ns[i].Key < ns[j].Key })
		for _, n := range ns {
			if v := d.Nodes[n.ID]; v.Ready {
				d.Ready = append(d.Ready, v)
			}
		}
	}
	return d, nil
}
func validateObservation(o DecisionObservation) error {
	if o.Capacity <= 0 || o.ActiveSlots < 0 || o.QuarantinedSlots < 0 || o.Now < 0 {
		return invalid(InvalidPolicy, "observation", "invalid capacity or clock observation")
	}
	if o.ActiveSlots > o.Capacity || o.QuarantinedSlots > o.Capacity-o.ActiveSlots {
		return invalid(InvalidPolicy, "observation", "slot ownership exceeds capacity")
	}
	return nil
}
func copyNodeSnapshot(s DecisionSnapshot) (map[NodeID]NodeSnapshot, error) {
	nodes := make(map[NodeID]NodeSnapshot)
	for _, t := range s.Bundle.Tasks {
		for _, n := range t.Graph.Nodes {
			v, ok := s.Nodes[n.ID]
			if !ok {
				return nil, &IntegrityError{n.ID, "missing current projection"}
			}
			if err := validateNodeSnapshot(n, v); err != nil {
				return nil, err
			}
			for _, a := range v.Outputs {
				if a.Project != s.Bundle.Project {
					return nil, &IntegrityError{n.ID, "accepted Artifact project mismatch"}
				}
			}
			nodes[n.ID] = v
		}
	}
	if len(nodes) != len(s.Nodes) {
		return nil, &IntegrityError{Detail: "noncurrent projection in snapshot"}
	}
	return nodes, nil
}
func validateNodeSnapshot(n Node, v NodeSnapshot) error {
	switch v.State {
	case NodePending, NodeRunning, NodeParked, NodeSucceeded, NodeFailed, NodeSkipped:
	default:
		return &IntegrityError{n.ID, "unknown Node state"}
	}
	if v.RetryNotBefore < 0 {
		return &IntegrityError{n.ID, "negative retry deadline"}
	}
	if v.State == NodeSucceeded {
		for _, outcome := range n.Outcomes {
			if outcome == v.Outcome && v.AcceptedRun != "" {
				return validateAcceptedOutputs(n, v)
			}
		}
		return &IntegrityError{n.ID, "success lacks accepted Run or declared outcome"}
	}
	return nil
}
func validateAcceptedOutputs(n Node, v NodeSnapshot) error {
	if len(v.Outputs) != len(n.Outputs) {
		return &IntegrityError{n.ID, "accepted output count mismatch"}
	}
	for _, port := range n.Outputs {
		a, ok := v.Outputs[port.Name]
		if !ok || a.ID == "" || a.ProducerRun != v.AcceptedRun {
			return &IntegrityError{n.ID, "missing output from accepted Run"}
		}
		if a.Type != port.Type || a.Version != port.Version {
			return &IntegrityError{n.ID, "accepted output port mismatch"}
		}
	}
	return nil
}

func decideTaskNodes(t Task, deps []DecisionReason, s map[NodeID]NodeSnapshot, o DecisionObservation, p ProjectKey, d *FrontierDecision) error {
	skip := dependencyFailed(deps) && !taskStarted(t, s)
	for _, n := range orderedNodes(t.Graph) {
		v := NodeDecision{Task: t.ID, Node: n.ID, State: s[n.ID].State}
		if skip && v.State == NodePending {
			v.State = NodeSkipped
			v.Reasons = append([]DecisionReason(nil), deps...)
		} else if v.State == NodePending {
			var err error
			v, err = incomingDecision(t.Graph, n, s, p)
			if err != nil {
				return err
			}
			v.Task = t.ID
			if v.State == NodePending {
				admitNode(&v, s[n.ID], deps, o)
			}
		} else if v.State == NodeParked {
			v.Reasons = []DecisionReason{{Code: "parked"}}
		}
		d.Nodes[n.ID] = v
		next := s[n.ID]
		next.State = v.State
		s[n.ID] = next
	}
	return nil
}
func admitNode(d *NodeDecision, n NodeSnapshot, deps []DecisionReason, o DecisionObservation) {
	d.Reasons = append(d.Reasons, deps...)
	if n.ActiveRun != "" {
		d.Reasons = append(d.Reasons, DecisionReason{Code: "active_run"})
	}
	if n.RetryNotBefore > o.Now {
		d.Reasons = append(d.Reasons, DecisionReason{Code: "retry_wait"})
	}
	if o.ActiveSlots+o.QuarantinedSlots == o.Capacity {
		code := "capacity_wait"
		if o.ActiveSlots == 0 {
			code = "quarantine_wait"
		}
		d.Reasons = append(d.Reasons, DecisionReason{Code: code})
	}
	sortReasons(d.Reasons)
	d.Ready = len(d.Reasons) == 0
}
func sortedReadyTasks(tasks []Task) []Task {
	result := append([]Task(nil), tasks...)
	sort.Slice(result, func(i, j int) bool {
		if result[i].Priority != result[j].Priority {
			return result[i].Priority > result[j].Priority
		}
		return result[i].Key < result[j].Key
	})
	return result
}
func orderedTasks(b GoalBundle) []Task {
	left := sortedReadyTasks(b.Tasks)
	states := make(map[TaskID]TaskState)
	result := make([]Task, 0, len(left))
	for len(left) > 0 {
		for i, t := range left {
			if !taskSourcesVisited(b.Edges, t.ID, states) {
				continue
			}
			result = append(result, t)
			states[t.ID] = TaskPending
			left = append(left[:i], left[i+1:]...)
			break
		}
	}
	return result
}
func taskSourcesVisited(edges []TaskEdge, id TaskID, states map[TaskID]TaskState) bool {
	for _, e := range edges {
		if e.To == id && states[e.From] == "" {
			return false
		}
	}
	return true
}
