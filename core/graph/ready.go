package graph

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

// Ready expects a validated graph and Goal landing flags. A cross-Goal
// dependency holds the entire dependent Goal until its source Goal has landed.
// Returned slices do not alias the input.
func Ready(tasks []Task, edges []Edge, landed map[string]bool) []TaskRef {
	states := make(map[taskKey]Status, len(tasks))
	for _, task := range tasks {
		states[taskKey{task.GoalID, task.ID}] = task.Status
	}
	counts := make(map[taskKey]int)
	waiting := make(map[taskKey]bool)
	waitingGoals := make(map[string]bool)
	for _, edge := range edges {
		if source := edge.SourceGoal(); source != edge.GoalID && !landed[source] {
			waitingGoals[edge.GoalID] = true
		}
		key := taskKey{edge.GoalID, edge.To}
		counts[key]++
		if states[taskKey{edge.SourceGoal(), edge.From}] != Done {
			waiting[key] = true
		}
	}
	var result []TaskRef
	for _, task := range tasks {
		if waitingGoals[task.GoalID] {
			continue
		}
		if (task.Status == Pending || task.Status == ReadyStatus) && !waiting[taskKey{task.GoalID, task.ID}] {
			result = append(result, TaskRef{task.GoalID, task.ID, slices.Clone(task.Touches)})
		}
	}
	slices.SortFunc(result, func(a, b TaskRef) int {
		if order := cmp.Compare(counts[taskKey{a.GoalID, a.ID}], counts[taskKey{b.GoalID, b.ID}]); order != 0 {
			return order
		}
		if order := cmp.Compare(a.ID, b.ID); order != 0 {
			return order
		}
		return cmp.Compare(a.GoalID, b.GoalID)
	})
	return result
}

// Startable greedily selects a mutually non-overlapping subset in input order.
// Slot limits belong to the caller; running contains only active tasks.
func Startable(ready []TaskRef, running []Task, shared []string) []TaskRef {
	active := make([]TaskRef, 0, len(running)+len(ready))
	for _, task := range running {
		active = append(active, TaskRef{task.GoalID, task.ID, task.Touches})
	}
	var result []TaskRef
	for _, task := range ready {
		if blockedBy(task, active, shared) {
			continue
		}
		task.Touches = slices.Clone(task.Touches)
		result = append(result, task)
		active = append(active, task)
	}
	return result
}

func blockedBy(task TaskRef, active []TaskRef, shared []string) bool {
	for _, other := range active {
		if task.GoalID == other.GoalID && task.ID == other.ID {
			return true
		}
		// Only stored empty declarations are exclusive with every task.
		if len(task.Touches) == 0 || len(other.Touches) == 0 {
			return true
		}
		a, b := exclusiveTouches(task.Touches, shared), exclusiveTouches(other.Touches, shared)
		if len(a) > 0 && len(b) > 0 && TouchesOverlap(a, b) {
			return true
		}
	}
	return false
}

func exclusiveTouches(touches, shared []string) []string {
	var result []string
	for _, touch := range touches {
		if !slices.ContainsFunc(shared, func(prefix string) bool {
			return strings.HasPrefix(normalizedPrefix(touch), normalizedPrefix(prefix))
		}) {
			result = append(result, touch)
		}
	}
	return result
}

func TouchesOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, left := range a {
		x := normalizedPrefix(left)
		for _, right := range b {
			y := normalizedPrefix(right)
			if strings.HasPrefix(x, y) || strings.HasPrefix(y, x) {
				return true
			}
		}
	}
	return false
}

func normalizedPrefix(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, `\`, "/"))
	clean := path.Clean(value)
	if clean == "." {
		return ""
	}
	if strings.HasSuffix(value, "/") {
		clean += "/"
	}
	return clean
}
