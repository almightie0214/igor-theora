package graph

import (
	"errors"
	"fmt"
	"strings"
)

var ErrExecutionTargetUnknown = errors.New("execution target is not an eligible project task or goal")
var ErrExecutionTargetEnded = errors.New("execution target has no unfinished project tasks")

func controlTaskEnded(task Task) bool {
	return task.Status == Done || (task.Status == Blocked && strings.HasPrefix(task.BlockedReason, "closed: "))
}

// The store excludes comparisons and reserved roles before calling this.
func ExecutionScope(tasks []Task, edges []Edge, scope string, targets []string, start bool) ([]TaskRef, error) {
	wanted, err := checkExecutionTargets(scope, targets)
	if err != nil {
		return nil, err
	}
	visit, err := executionRoots(tasks, scope, wanted)
	if err != nil {
		return nil, err
	}
	byKey := make(map[taskKey]Task, len(tasks))
	for _, task := range tasks {
		byKey[taskKey{task.GoalID, task.ID}] = task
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

func executionRoots(tasks []Task, scope string, wanted map[string]bool) ([]taskKey, error) {
	found := make(map[string]bool, len(wanted))
	var roots []taskKey
	for _, task := range tasks {
		target := task.GoalID + "/" + task.ID
		if scope == "goal" {
			target = task.GoalID
		}
		if scope != "project" && !wanted[target] {
			continue
		}
		if scope == "tasks" && controlTaskEnded(task) {
			return nil, fmt.Errorf("%s: %w", target, ErrExecutionTargetEnded)
		}
		found[target] = true
		roots = append(roots, taskKey{task.GoalID, task.ID})
	}
	if scope != "project" && len(found) != len(wanted) {
		return nil, ErrExecutionTargetUnknown
	}
	return roots, nil
}

func checkExecutionTargets(scope string, targets []string) (map[string]bool, error) {
	switch scope {
	case "project":
		if len(targets) == 0 {
			return nil, nil
		}
	case "goal", "task":
		if len(targets) == 1 {
			return executionTargetSet(scope, targets)
		}
	case "tasks":
		if len(targets) > 0 {
			return executionTargetSet(scope, targets)
		}
	}
	return nil, fmt.Errorf("invalid execution scope %q and targets %q", scope, targets)
}

func executionTargetSet(scope string, targets []string) (map[string]bool, error) {
	wanted := make(map[string]bool, len(targets))
	for _, target := range targets {
		goal, id, hasTask := strings.Cut(target, "/")
		valid := ValidGoalID(goal) && !hasTask
		if scope != "goal" {
			valid = ValidGoalID(goal) && hasTask && ValidTaskID(id)
		}
		if !valid || wanted[target] {
			return nil, fmt.Errorf("invalid or duplicate execution target %q in scope %q", target, scope)
		}
		wanted[target] = true
	}
	return wanted, nil
}

// Admission owns Goal request ordering, slots and touches.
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
