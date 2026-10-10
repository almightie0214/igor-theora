package graph

import (
	"fmt"
	"slices"
	"strings"
)

// Validate checks task identity uniqueness, edge endpoints and acyclicity.
func Validate(tasks []Task, edges []Edge) error {
	nodes := make(map[taskKey]bool, len(tasks))
	for i, task := range tasks {
		key := taskKey{task.GoalID, task.ID}
		if nodes[key] {
			return &SpecError{"duplicate_task", fmt.Sprintf("tasks[%d].id", i), task.GoalID + "/" + task.ID}
		}
		nodes[key] = true
	}
	adj := make(map[taskKey][]taskKey)
	seen := make(map[Edge]bool)
	for i, edge := range edges {
		path := fmt.Sprintf("edges[%d]", i)
		edge.FromGoal = edge.SourceGoal()
		from, to := taskKey{edge.FromGoal, edge.From}, taskKey{edge.GoalID, edge.To}
		if !nodes[to] || edge.FromGoal == edge.GoalID && !nodes[from] {
			return &SpecError{"missing_dependency", path, edge.GoalID + ": " + edge.From + " -> " + edge.To}
		}
		if from == to {
			return &SpecError{"self_dependency", path, edge.From}
		}
		if seen[edge] {
			return &SpecError{"duplicate_edge", path, edge.From + " -> " + edge.To}
		}
		seen[edge] = true
		if edge.FromGoal == edge.GoalID {
			adj[from] = append(adj[from], to)
		}
	}
	return detectCycle(tasks, adj)
}

func detectCycle(tasks []Task, adj map[taskKey][]taskKey) error {
	colors := make(map[taskKey]int)
	var stack []taskKey
	var visit func(taskKey) error
	visit = func(node taskKey) error {
		if colors[node] == 2 {
			return nil
		}
		if colors[node] == 1 {
			cycle := append(slices.Clone(stack[slices.Index(stack, node):]), node)
			labels := make([]string, len(cycle))
			for i, key := range cycle {
				labels[i] = key.goal + "/" + key.id
			}
			return &SpecError{"cycle", "$.tasks", strings.Join(labels, " -> ")}
		}
		colors[node] = 1
		stack = append(stack, node)
		for _, next := range adj[node] {
			if err := visit(next); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		colors[node] = 2
		return nil
	}
	for _, task := range tasks {
		if err := visit(taskKey{task.GoalID, task.ID}); err != nil {
			return err
		}
	}
	return nil
}
