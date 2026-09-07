package flow

import "fmt"

func validateExecution(g ExecutionGraph, path string, globalIDs map[NodeID]bool) error {
	if len(g.Nodes) == 0 {
		return invalid(InvalidDefinition, path, "nodes required")
	}
	nodes := make(map[NodeID]Node)
	keys := make(map[NodeKey]bool)
	for i, n := range g.Nodes {
		p := fmt.Sprintf("%s.nodes[%d]", path, i)
		if globalIDs[n.ID] || keys[n.Key] {
			return invalid(DuplicateDefinition, p, "duplicate node identity or key")
		}
		if err := validateNode(n, p); err != nil {
			return err
		}
		globalIDs[n.ID] = true
		keys[n.Key] = true
		nodes[n.ID] = n
	}
	if err := validateExecutionEdges(g.Edges, nodes, path+".edges"); err != nil {
		return err
	}
	arcs := make(map[NodeID][]NodeID)
	for _, e := range g.Edges {
		arcs[e.From] = append(arcs[e.From], e.To)
	}
	if hasCycle(arcs) {
		return invalid(CycleDetected, path, "execution graph must be acyclic")
	}
	if err := validateBindings(g, path); err != nil {
		return err
	}
	if err := validateDevelopmentGraph(g); err != nil {
		return err
	}
	return validateCompletion(g, arcs, nodes, path+".completion_nodes")
}

func validateTaskEdges(edges []TaskEdge, tasks map[TaskID]bool) error {
	seen := make(map[TaskEdge]bool)
	arcs := make(map[TaskID][]TaskID)
	for i, e := range edges {
		path := fmt.Sprintf("goal.edges[%d]", i)
		if !tasks[e.From] || !tasks[e.To] {
			return invalid(DanglingReference, path, "task outside this goal")
		}
		if e.From == e.To || e.Kind != RequiresSuccess {
			return invalid(InvalidEdge, path, "task edges require success and distinct endpoints")
		}
		if seen[e] {
			return invalid(DuplicateDefinition, path, "duplicate task edge")
		}
		seen[e] = true
		arcs[e.From] = append(arcs[e.From], e.To)
	}
	if hasCycle(arcs) {
		return invalid(CycleDetected, "goal.edges", "task graph must be acyclic")
	}
	return nil
}

// Kahn traversal avoids recursion depth depending on caller-controlled graph size.
func hasCycle[ID comparable](arcs map[ID][]ID) bool {
	degree := make(map[ID]int)
	for from, targets := range arcs {
		if _, ok := degree[from]; !ok {
			degree[from] = 0
		}
		for _, to := range targets {
			degree[to]++
		}
	}
	queue := make([]ID, 0, len(degree))
	for id, d := range degree {
		if d == 0 {
			queue = append(queue, id)
		}
	}
	visited := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		visited++
		for _, to := range arcs[id] {
			degree[to]--
			if degree[to] == 0 {
				queue = append(queue, to)
			}
		}
	}
	return visited != len(degree)
}

func validateCompletion(g ExecutionGraph, arcs map[NodeID][]NodeID, nodes map[NodeID]Node, path string) error {
	if len(g.CompletionNodes) == 0 {
		return invalid(InvalidCompletion, path, "completion nodes required")
	}
	seen := make(map[NodeID]bool)
	for _, id := range g.CompletionNodes {
		if _, ok := nodes[id]; !ok {
			return invalid(InvalidCompletion, path, "unknown completion node")
		}
		if seen[id] || len(arcs[id]) != 0 {
			return invalid(InvalidCompletion, path, "duplicate or nonleaf completion node")
		}
		seen[id] = true
	}
	for _, n := range g.Nodes {
		if len(arcs[n.ID]) == 0 && !seen[n.ID] {
			if binding, ok := developmentBinding(g, n.ID); ok && binding.Retired {
				continue
			}
			return invalid(InvalidCompletion, path, "every leaf must be a completion node")
		}
	}
	return nil
}
