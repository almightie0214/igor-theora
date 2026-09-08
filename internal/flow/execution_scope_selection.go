package flow

import "unicode/utf8"

func indexScopeSnapshots(project ProjectKey, snapshots []DecisionSnapshot) (map[ScopeTaskRef]scopeTask, map[GoalID]bool, error) {
	if blank(project) || !utf8.ValidString(string(project)) {
		return nil, nil, invalid(InvalidScope, "scope.project", "valid Project identity required")
	}
	index := make(map[ScopeTaskRef]scopeTask)
	goals := make(map[GoalID]bool)
	taskIDs := make(map[TaskID]bool)
	for _, s := range snapshots {
		if goals[s.Bundle.ID] {
			return nil, nil, invalid(DuplicateDefinition, "scope.goals", "duplicate current Goal")
		}
		// Reuse current-projection validation and template completion semantics.
		// The artificial observation does not escape as readiness or authority.
		d, err := DecideFrontier(project, s.Bundle.ID, s, DecisionObservation{Capacity: 1})
		if err != nil {
			return nil, nil, err
		}
		goals[s.Bundle.ID] = true
		for _, task := range s.Bundle.Tasks {
			if taskIDs[task.ID] {
				return nil, nil, invalid(DuplicateDefinition, "scope.tasks", "duplicate Project Task identity")
			}
			taskIDs[task.ID] = true
			ref := ScopeTaskRef{Goal: s.Bundle.ID, Task: task.ID}
			t := scopeTask{ref: ref, task: task, nodes: s.Nodes, state: d.Tasks[task.ID]}
			for _, edge := range s.Bundle.Edges {
				if edge.To == task.ID {
					t.parents = append(t.parents, ScopeTaskRef{Goal: s.Bundle.ID, Task: edge.From})
				}
			}
			if err := validateScopeCompletion(t, d.Tasks); err != nil {
				return nil, nil, err
			}
			index[ref] = t
		}
	}
	return index, goals, nil
}

func validateScopeCompletion(t scopeTask, states map[TaskID]TaskState) error {
	for _, n := range t.task.Graph.Nodes {
		v := t.nodes[n.ID]
		if v.State == NodeRunning && blank(v.ActiveRun) {
			return &IntegrityError{Node: n.ID, Detail: "running scope Node lacks active Run"}
		}
	}
	if t.state != TaskSucceeded {
		return nil
	}
	if len(scopeActiveRuns(t)) != 0 {
		return &IntegrityError{Detail: "completed scope Task still has an active Run"}
	}
	for _, parent := range t.parents {
		if states[parent.Task] != TaskSucceeded {
			return &IntegrityError{Detail: "completed scope Task has incomplete current dependency"}
		}
	}
	return nil
}

func selectScopeTargets(s ExecutionScopeSelection, index map[ScopeTaskRef]scopeTask, goals map[GoalID]bool) ([]ScopeTaskRef, error) {
	selected := make(map[ScopeTaskRef]bool)
	switch s.Mode {
	case ScopeProject:
		if len(s.Goals) != 0 || len(s.Endpoints) != 0 {
			return nil, invalid(InvalidScope, "scope.selection", "Project selection cannot contain Goals or endpoints")
		}
		for ref := range index {
			selected[ref] = true
		}
	case ScopeGoals:
		if err := selectScopeGoals(s, index, goals, selected); err != nil {
			return nil, err
		}
	case ScopeThroughTasks:
		if len(s.Goals) != 0 || len(s.Endpoints) == 0 {
			return nil, invalid(InvalidScope, "scope.selection", "Task selection requires only endpoints")
		}
		for _, ref := range s.Endpoints {
			if _, ok := index[ref]; !ok {
				return nil, invalid(InvalidScope, "scope.endpoints", "endpoint outside admitted current Project/Goal")
			}
			selected[ref] = true
		}
	default:
		return nil, invalid(InvalidScope, "scope.mode", "unsupported selection mode")
	}
	return sortedScopeRefs(selected), nil
}

func selectScopeGoals(s ExecutionScopeSelection, index map[ScopeTaskRef]scopeTask, goals map[GoalID]bool, selected map[ScopeTaskRef]bool) error {
	if len(s.Goals) == 0 || len(s.Endpoints) != 0 {
		return invalid(InvalidScope, "scope.selection", "Goal selection requires only Goals")
	}
	wanted := make(map[GoalID]bool)
	for _, goal := range s.Goals {
		if !goals[goal] {
			return invalid(InvalidScope, "scope.goals", "Goal outside admitted current Project")
		}
		wanted[goal] = true
	}
	for ref := range index {
		if wanted[ref.Goal] {
			selected[ref] = true
		}
	}
	return nil
}
