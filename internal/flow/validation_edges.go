package flow

import "fmt"

func validateExecutionEdges(edges []Edge, nodes map[NodeID]Node, path string) error {
	seen := make(map[Edge]bool)
	outcomes := make(map[[2]NodeID]string)
	for i, e := range edges {
		p := fmt.Sprintf("%s[%d]", path, i)
		source, ok := nodes[e.From]
		if !ok {
			return invalid(DanglingReference, p, "source outside this task")
		}
		target, ok := nodes[e.To]
		if !ok {
			return invalid(DanglingReference, p, "target outside this task")
		}
		if e.From == e.To {
			return invalid(InvalidEdge, p, "self edge")
		}
		if seen[e] {
			return invalid(DuplicateDefinition, p, "duplicate edge")
		}
		seen[e] = true
		if err := validateEdgeContract(e, source, target, p); err != nil {
			return err
		}
		if e.Kind == OnOutcome {
			pair := [2]NodeID{e.From, e.To}
			if previous, ok := outcomes[pair]; ok && previous != e.Outcome {
				return invalid(InvalidOutcome, p, "contradictory AND outcomes")
			}
			outcomes[pair] = e.Outcome
		}
	}
	return nil
}

func validateEdgeContract(e Edge, source, target Node, path string) error {
	switch e.Kind {
	case RequiresSuccess, RequiresTerminal, OrdersAfter:
		if e.Outcome != "" || e.Input != "" || e.Output != "" {
			return invalid(InvalidEdge, path, "ordering edge cannot bind outcome or ports")
		}
	case OnOutcome:
		if e.Input != "" || e.Output != "" {
			return invalid(InvalidEdge, path, "outcome edge cannot bind ports")
		}
		if !declaresOutcome(source, e.Outcome) {
			return invalid(InvalidOutcome, path, "source does not declare outcome")
		}
	case Consumes:
		if e.Outcome != "" {
			return invalid(InvalidEdge, path, "consumes cannot bind outcome")
		}
		return validatePortBinding(e, source, target, path)
	default:
		return invalid(InvalidEdge, path, "unsupported edge kind")
	}
	return nil
}

func declaresOutcome(n Node, label string) bool {
	for _, outcome := range n.Outcomes {
		if outcome == label {
			return true
		}
	}
	return false
}

func portNamed(ports []Port, name string) (Port, bool) {
	for _, p := range ports {
		if p.Name == name {
			return p, true
		}
	}
	return Port{}, false
}

func validatePortBinding(e Edge, source, target Node, path string) error {
	output, ok := portNamed(source.Outputs, e.Output)
	if !ok {
		return invalid(InvalidPort, path, "unknown source output")
	}
	input, ok := portNamed(target.Inputs, e.Input)
	if !ok {
		return invalid(InvalidPort, path, "unknown target input")
	}
	if output.Type != input.Type || output.Version != input.Version {
		return invalid(InvalidPort, path, "port type/version mismatch")
	}
	return nil
}

func validateBindings(g ExecutionGraph, path string) error {
	type binding struct {
		node NodeID
		port string
	}
	counts := make(map[binding]int)
	for _, e := range g.Edges {
		if e.Kind == Consumes {
			counts[binding{e.To, e.Input}]++
		}
	}
	for _, n := range g.Nodes {
		for _, p := range n.Inputs {
			if counts[binding{n.ID, p.Name}] != 1 {
				return invalid(InvalidPort, path, "each input needs exactly one producer binding")
			}
		}
	}
	return nil
}
