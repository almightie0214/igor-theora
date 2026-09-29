package flow

import "sort"

// DecideFrontier returns proposed projections, not execution authority. Claim must
// re-evaluate against its own transaction snapshot. No input maps are mutated.
func DecideFrontier(project ProjectKey, goal GoalID, s DecisionSnapshot, o DecisionObservation) (FrontierDecision, error) {
	d := FrontierDecision{Units: make(map[WorkID]WorkDecision), Tasks: make(map[TaskID]TaskState)}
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
		d.Tasks[t.ID] = completeTask(t, reasons, nodes, d.Units)
	}
	d.Goal = completeGoal(d.Tasks)
	for _, t := range sortedReadyTasks(s.Bundle.Tasks) {
		ns := append([]WorkUnit(nil), t.Workflow.Units...)
		sort.Slice(ns, func(i, j int) bool { return ns[i].Key < ns[j].Key })
		for _, n := range ns {
			if v := d.Units[n.ID]; v.Ready {
				d.Ready = append(d.Ready, v)
			}
		}
	}
	return d, nil
}
func validateObservation(o DecisionObservation) error {
	if o.Now < 0 {
		return invalid(InvalidPolicy, "observation", "invalid clock observation")
	}
	return nil
}
func copyNodeSnapshot(s DecisionSnapshot) (map[WorkID]WorkSnapshot, error) {
	nodes := make(map[WorkID]WorkSnapshot)
	for _, t := range s.Bundle.Tasks {
		for _, n := range t.Workflow.Units {
			v, ok := s.Units[n.ID]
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
	if len(nodes) != len(s.Units) {
		return nil, &IntegrityError{Detail: "noncurrent projection in snapshot"}
	}
	return nodes, nil
}
func validateNodeSnapshot(n WorkUnit, v WorkSnapshot) error {
	switch v.State {
	case WorkPending, WorkRunning, WorkParked, WorkSucceeded, WorkFailed, WorkSkipped:
	default:
		return &IntegrityError{n.ID, "unknown WorkUnit state"}
	}
	if v.RetryNotBefore < 0 {
		return &IntegrityError{n.ID, "negative retry deadline"}
	}
	if v.State == WorkSucceeded {
		for _, outcome := range n.Outcomes {
			if outcome == v.Outcome && v.AcceptedRun != "" {
				return validateAcceptedOutputs(n, v)
			}
		}
		return &IntegrityError{n.ID, "success lacks accepted Run or declared outcome"}
	}
	return nil
}
func validateAcceptedOutputs(n WorkUnit, v WorkSnapshot) error {
	if len(v.Outputs) != len(n.Outputs) {
		return &IntegrityError{n.ID, "accepted output count mismatch"}
	}
	for _, port := range n.Outputs {
		a, ok := v.Outputs[port.Name]
		if !ok || a.ID == "" || a.ProducerRun != v.AcceptedRun {
			return &IntegrityError{n.ID, "missing output from accepted Run"}
		}
		if a.Type != port.Type {
			return &IntegrityError{n.ID, "accepted output port mismatch"}
		}
	}
	return nil
}

func decideTaskNodes(t Task, deps []DecisionReason, s map[WorkID]WorkSnapshot, o DecisionObservation, p ProjectKey, d *FrontierDecision) error {
	skip := dependencyFailed(deps) && !taskStarted(t, s)
	for _, n := range orderedNodes(t.Workflow) {
		v := WorkDecision{Task: t.ID, WorkUnit: n.ID, State: s[n.ID].State, ExclusionSource: s[n.ID].ExclusionSource}
		if skip && v.State == WorkPending {
			v.State = WorkSkipped
			v.Reasons = append([]DecisionReason(nil), deps...)
		} else if v.State == WorkPending {
			var err error
			v, err = incomingDecision(t.Workflow, n, s, p)
			if err != nil {
				return err
			}
			v.Task = t.ID
			if v.State == WorkPending {
				admitNode(&v, s[n.ID], deps, o)
			}
		} else if v.State == WorkParked {
			v.Reasons = []DecisionReason{{Code: "parked"}}
		}
		if v.State == WorkSkipped && v.ExclusionSource == "" {
			v.ExclusionSource = conditionalWorkExclusion(t.Workflow, n.ID, s, v.Reasons)
		}
		d.Units[n.ID] = v
		next := s[n.ID]
		next.State = v.State
		next.ExclusionSource = v.ExclusionSource
		s[n.ID] = next
	}
	return nil
}
func admitNode(d *WorkDecision, n WorkSnapshot, deps []DecisionReason, o DecisionObservation) {
	d.Reasons = append(d.Reasons, deps...)
	if n.HoldReason != "" {
		d.Reasons = append(d.Reasons, DecisionReason{Code: n.HoldReason})
	}
	if n.ActiveRun != "" {
		d.Reasons = append(d.Reasons, DecisionReason{Code: "active_run"})
	}
	if n.RetryNotBefore > o.Now {
		d.Reasons = append(d.Reasons, DecisionReason{Code: "retry_wait"})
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
