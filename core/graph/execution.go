package graph

import (
	"errors"
	"fmt"
	"strings"
)

var ErrExecutionTargetUnknown = errors.New("execution target is not an eligible project task or goal")

// ExecutionScope computes a request-time snapshot over ordinary project tasks.
// The store excludes comparisons and reserved roles before calling it. Start
// adds unfinished prerequisites; stop never expands beyond the named scope.
func ExecutionScope(tasks []Task, edges []Edge, scope, target string, start bool) ([]TaskRef, error) {
	if err := checkExecutionTarget(scope, target); err != nil {
		return nil, err
	}
	byKey := make(map[taskKey]Task, len(tasks))
	var visit []taskKey
	found := scope == "project"
	for _, task := range tasks {
		key := taskKey{task.GoalID, task.ID}
		byKey[key] = task
		if scope == "project" || target == task.GoalID || target == task.GoalID+"/"+task.ID {
			found = true
			visit = append(visit, key)
		}
	}
	if !found {
		return nil, ErrExecutionTargetUnknown
	}
	before := make(map[taskKey][]taskKey)
	if start {
		for _, edge := range edges {
			key := taskKey{edge.GoalID, edge.To}
			before[key] = append(before[key], taskKey{edge.SourceGoal(), edge.From})
		}
	}
	seen := make(map[taskKey]bool)
	for i := 0; i < len(visit); i++ {
		key := visit[i]
		task, exists := byKey[key]
		if seen[key] || !exists || controlTaskEnded(task) {
			continue
		}
		seen[key] = true
		visit = append(visit, before[key]...)
	}
	var result []TaskRef
	for _, task := range tasks {
		if seen[taskKey{task.GoalID, task.ID}] {
			result = append(result, taskRef(task))
		}
	}
	return result, nil
}

func checkExecutionTarget(scope, target string) error {
	goal, id, hasTask := strings.Cut(target, "/")
	switch scope {
	case "project":
		if target == "" {
			return nil
		}
	case "goal":
		if validID(goal) && !hasTask {
			return nil
		}
	case "task":
		if validID(goal) && hasTask && validID(id) {
			return nil
		}
	}
	return fmt.Errorf("invalid execution scope %q and target %q", scope, target)
}

// ExecutionCandidates includes explicitly selected paused tasks without changing
// their saved state. Dependencies still apply; blocked causes are never cleared.
// Goal request ordering, slots and touches are applied by admission, not here.
func ExecutionCandidates(tasks []Task, edges []Edge, selected []TaskRef) []TaskRef {
	chosen := make(map[taskKey]bool, len(selected))
	for _, ref := range selected {
		chosen[taskKey{ref.GoalID, ref.ID}] = true
	}
	input := append([]Task(nil), tasks...)
	for i := range input {
		if input[i].Status == Paused && chosen[taskKey{input[i].GoalID, input[i].ID}] {
			input[i].Status = ReadyStatus
		}
	}
	var result []TaskRef
	for _, ref := range Ready(input, edges) {
		if chosen[taskKey{ref.GoalID, ref.ID}] {
			result = append(result, ref)
		}
	}
	return result
}
