package graph

// ChainLengths expects a validated DAG and counts unfinished descendants along
// the longest path, excluding the task itself. Keys are goal/task identities.
func ChainLengths(tasks []Task, edges []Edge) map[string]int {
	live := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		live[task.GoalID+"/"+task.ID] = !controlTaskEnded(task)
	}
	after := make(map[string][]string)
	for _, edge := range edges {
		from, to := edge.SourceGoal()+"/"+edge.From, edge.GoalID+"/"+edge.To
		if live[from] && live[to] {
			after[from] = append(after[from], to)
		}
	}
	lengths := make(map[string]int, len(tasks))
	var visit func(string) int
	visit = func(key string) int {
		if length, seen := lengths[key]; seen {
			return length
		}
		length := 0
		for _, next := range after[key] {
			length = max(length, 1+visit(next))
		}
		lengths[key] = length
		return length
	}
	for key, unfinished := range live {
		if unfinished {
			visit(key)
		}
	}
	return lengths
}

// PriorityGroups keeps every Goal's full unfinished prerequisite closure even
// when a shared member receives a higher rank from another Goal. Task ranks use
// goal/task keys; group members follow input order and do not alias touches.
func PriorityGroups(tasks []Task, edges []Edge, positions map[string]int) (map[string]int, map[string][]TaskRef) {
	live := make(map[string]bool, len(tasks))
	roots := make(map[string][]string)
	for _, task := range tasks {
		key := task.GoalID + "/" + task.ID
		live[key] = !controlTaskEnded(task)
		roots[task.GoalID] = append(roots[task.GoalID], key)
	}
	before := make(map[string][]string)
	for _, edge := range edges {
		to := edge.GoalID + "/" + edge.To
		before[to] = append(before[to], edge.SourceGoal()+"/"+edge.From)
	}
	ranks, groups := make(map[string]int), make(map[string][]TaskRef)
	for goal, rank := range positions {
		if rank <= 0 {
			continue
		}
		seen := make(map[string]bool)
		queue := append([]string(nil), roots[goal]...)
		for i := 0; i < len(queue); i++ {
			key := queue[i]
			if seen[key] || !live[key] {
				continue
			}
			seen[key] = true
			queue = append(queue, before[key]...)
			if ranks[key] == 0 || rank < ranks[key] {
				ranks[key] = rank
			}
		}
		groups[goal] = nil
		for _, task := range tasks {
			if seen[task.GoalID+"/"+task.ID] {
				groups[goal] = append(groups[goal], taskRef(task))
			}
		}
	}
	return ranks, groups
}
