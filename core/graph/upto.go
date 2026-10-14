package graph

import (
	"slices"
	"strings"
)

// UpTo returns unfinished tasks through the registration boundary and their
// unfinished prerequisites, regardless of prerequisite sequence or Goal.
// Results follow input order and do not alias the input touches.
func UpTo(tasks []Task, edges []Edge, boundary int) []TaskRef {
	byKey := make(map[taskKey]Task, len(tasks))
	var queue []taskKey
	for _, task := range tasks {
		key := taskKey{task.GoalID, task.ID}
		byKey[key] = task
		if task.Seq <= boundary && !controlTaskEnded(task) {
			queue = append(queue, key)
		}
	}
	before := make(map[taskKey][]taskKey)
	for _, edge := range edges {
		key := taskKey{edge.GoalID, edge.To}
		before[key] = append(before[key], taskKey{edge.SourceGoal(), edge.From})
	}
	seen := make(map[taskKey]bool)
	for i := 0; i < len(queue); i++ {
		key := queue[i]
		if seen[key] {
			continue
		}
		if _, exists := byKey[key]; !exists {
			continue
		}
		seen[key] = true
		queue = append(queue, before[key]...)
	}
	var result []TaskRef
	for _, task := range tasks {
		key := taskKey{task.GoalID, task.ID}
		if seen[key] && !controlTaskEnded(task) {
			result = append(result, TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: slices.Clone(task.Touches)})
			delete(seen, key)
		}
	}
	return result
}

// LiveScope excludes stopped Goals' new work, retaining stored running Tasks.
func LiveScope(scope []TaskRef, tasks []Task, stopped map[string]bool) []TaskRef {
	running := make(map[taskKey]bool)
	for _, task := range tasks {
		if task.Status == Running {
			running[taskKey{task.GoalID, task.ID}] = true
		}
	}
	var live []TaskRef
	for _, r := range scope {
		if !stopped[r.GoalID] || running[taskKey{r.GoalID, r.ID}] {
			live = append(live, TaskRef{GoalID: r.GoalID, ID: r.ID, Touches: slices.Clone(r.Touches), Isolated: r.Isolated, Pair: r.Pair})
		}
	}
	return live
}

func controlTaskEnded(task Task) bool {
	return task.Status == Done || (task.Status == Blocked && strings.HasPrefix(task.BlockedReason, "closed: "))
}
