package flow

func taskDependencies(edges []TaskEdge, id TaskID, states map[TaskID]TaskState) []DecisionReason {
	var reasons []DecisionReason
	for _, e := range edges {
		if e.To != id || states[e.From] == TaskSucceeded {
			continue
		}
		code := "waiting_dependency"
		if states[e.From] == TaskFailed || states[e.From] == TaskSkipped {
			code = "dependency_failed"
		}
		reasons = append(reasons, DecisionReason{Code: code, SourceTask: e.From})
	}
	sortReasons(reasons)
	return reasons
}
func dependencyFailed(reasons []DecisionReason) bool {
	for _, r := range reasons {
		if r.Code == "dependency_failed" {
			return true
		}
	}
	return false
}
func taskStarted(t Task, nodes map[NodeID]NodeSnapshot) bool {
	for _, n := range t.Graph.Nodes {
		v := nodes[n.ID]
		if v.HasHistory || v.ActiveRun != "" || v.AcceptedRun != "" {
			return true
		}
		if v.State != NodePending && v.State != NodeSkipped {
			return true
		}
	}
	return false
}
func completeTask(t Task, deps []DecisionReason, nodes map[NodeID]NodeSnapshot, decisions map[NodeID]NodeDecision) TaskState {
	if dependencyFailed(deps) && !taskStarted(t, nodes) {
		return TaskSkipped
	}
	terminal, failed := true, false
	for _, n := range t.Graph.Nodes {
		terminal = terminal && nodeTerminal(nodes[n.ID].State)
		failed = failed || nodes[n.ID].State == NodeFailed
	}
	if terminal {
		if !failed && completionSucceeded(t, nodes) {
			return TaskSucceeded
		}
		return TaskFailed
	}
	if len(deps) > 0 && !taskStarted(t, nodes) {
		return TaskPending
	}
	for _, n := range t.Graph.Nodes {
		if nodeCanProgress(n.ID, nodes, decisions) {
			return TaskActive
		}
	}
	return TaskParked
}
func completionSucceeded(t Task, nodes map[NodeID]NodeSnapshot) bool {
	for _, id := range t.Graph.CompletionNodes {
		if nodes[id].State == NodeSucceeded {
			return true
		}
	}
	return false
}
func nodeCanProgress(id NodeID, nodes map[NodeID]NodeSnapshot, decisions map[NodeID]NodeDecision) bool {
	n := nodes[id]
	if n.State == NodeRunning {
		return true
	}
	if n.State != NodePending {
		return false
	}
	// A retry/capacity wait is finite only when the underlying dependencies
	// can run. Parked dependencies are not made active by an unrelated timer.
	for _, r := range decisions[id].Reasons {
		switch r.Code {
		case "waiting_dependency", "dependency_failed", "quarantine_wait":
			return false
		}
	}
	return true
}
func completeGoal(tasks map[TaskID]TaskState) GoalState {
	allTerminal, allSuccess, active := true, true, false
	for _, s := range tasks {
		allTerminal = allTerminal && taskTerminal(s)
		allSuccess = allSuccess && s == TaskSucceeded
		active = active || s == TaskActive
	}
	if allSuccess {
		return GoalSucceeded
	}
	if allTerminal {
		return GoalFailed
	}
	if active {
		return GoalActive
	}
	return GoalParked
}
