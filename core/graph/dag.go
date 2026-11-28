package graph

import (
	"fmt"
	"slices"
	"strings"
)

func Validate(tasks []Task, edges []Edge) error {
	return validateGraph(tasks, edges, false)
}

func validateGraph(tasks []Task, edges []Edge, allowOmittedRegistered bool) error {
	nodes, err := graphNodes(tasks)
	if err != nil {
		return err
	}
	adj := make(map[taskKey][]taskKey)
	seen := make(map[Edge]bool)
	for i, edge := range edges {
		if err := validateEdge(i, edge, nodes, seen, adj, allowOmittedRegistered); err != nil {
			return err
		}
	}
	return detectCycle(tasks, adj)
}

func graphNodes(tasks []Task) (map[taskKey]bool, error) {
	nodes := make(map[taskKey]bool, len(tasks))
	for i, task := range tasks {
		key := taskKey{task.GoalID, task.ID}
		if nodes[key] {
			return nil, &SpecError{"duplicate_task", fmt.Sprintf("tasks[%d].id", i), task.GoalID + "/" + task.ID}
		}
		nodes[key] = true
	}
	return nodes, nil
}

func validateEdge(i int, edge Edge, nodes map[taskKey]bool, seen map[Edge]bool, adj map[taskKey][]taskKey, allowOmittedRegistered bool) error {
	path := fmt.Sprintf("edges[%d]", i)
	edge.FromGoal = edge.SourceGoal()
	edge.FromReview = false
	from, to := taskKey{edge.FromGoal, edge.From}, taskKey{edge.GoalID, edge.To}
	local := edge.FromGoal == edge.GoalID
	omitted := allowOmittedRegistered && local && edge.GoalID != "" && ValidTaskID(edge.From) && !nodes[from]
	if !nodes[to] || (local && !nodes[from] && !omitted) {
		return &SpecError{"missing_dependency", path, edge.GoalID + ": " + edge.From + " -> " + edge.To}
	}
	if from == to {
		return &SpecError{"self_dependency", path, edge.From}
	}
	if seen[edge] {
		return &SpecError{"duplicate_edge", path, edge.From + " -> " + edge.To}
	}
	seen[edge] = true
	if local && !omitted {
		adj[from] = append(adj[from], to)
	}
	return nil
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
