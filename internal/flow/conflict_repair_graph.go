package flow

import "encoding/hex"

func buildConflictRepair(b GoalBundle, g ExecutionGraph, s DevelopmentExpansionSnapshot, analysis NodeID, m ConflictRepairMaterial) (GoalBundle, DevelopmentExpansionPlan, error) {
	c := m.Command
	nodes := make(map[NodeID]DevelopmentExpansionNode)
	for _, node := range s.Nodes {
		nodes[node.ID] = node
	}
	source := nodes[m.Source.Node]
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(c.Digest[:]), Source: source.ID, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, SnapshotDigest: developmentSnapshotDigest(s), TaskState: TaskActive, ReplaceReason: "conflict_repaired"}
	if c.Action != ConflictReprepare {
		p.Triage = NodeID(p.Identity + "/triage")
		p.CompletionNodes = sortValues(s.CompletionNodes)
		next, err := buildDevelopmentRevision(b, g, c.Task, DevelopmentExpansionApplication{Plan: p}, &m)
		return next, p, err
	}
	replaced, err := developmentReplacement(s, nodes, source.ID)
	if err != nil {
		return b, p, err
	}
	p.ReplaceNodes = replaced
	p.AddNodes, p.AddEdges, err = developmentOperationalAttempt(p.Identity, source.Round, source.BranchID)
	if err != nil {
		return b, p, err
	}
	// The parked conflict is historical, not a successful control predecessor. A
	// reprepare is gated directly by the accepted common Investigation. Fix instead
	// receives a real fix_assignment from the existing deterministic triage runner.
	p.AddEdges = append([]Edge{{From: analysis, To: p.AddNodes[0].ID, Kind: RequiresSuccess}}, p.AddEdges...)
	p.CompletionNodes = developmentCompletion(s.CompletionNodes, replaced, p.AddNodes[len(p.AddNodes)-1].ID)
	if err := validateRepairReplacement(g, p, analysis); err != nil {
		return b, p, err
	}
	bindings, err := developmentAttemptBindings(g, p, source.ID)
	if err != nil {
		return b, p, err
	}
	next, err := buildDevelopmentRevision(b, g, c.Task, DevelopmentExpansionApplication{Plan: p, Bindings: bindings}, &m)
	return next, p, err
}

func validateRepairReplacement(g ExecutionGraph, p DevelopmentExpansionPlan, analysis NodeID) error {
	// Analysis added completion wait edges. Exclude exactly that authenticated
	// control source; all other external dependency boundaries still fail closed.
	var edges []Edge
	for _, edge := range g.Edges {
		if edge.From == analysis && edge.Kind == RequiresSuccess {
			continue
		}
		edges = append(edges, edge)
	}
	g.Edges = edges
	return validateDevelopmentReplacementBindings(g, p)
}

func developmentAttemptBindings(g ExecutionGraph, p DevelopmentExpansionPlan, prepare NodeID) ([]Edge, error) {
	ids := make(map[DevelopmentStage]NodeID)
	review, ok := integrationAttemptStage(g, prepare, DevelopmentReview)
	if !ok {
		return nil, ErrConflictRepair
	}
	for _, n := range p.AddNodes {
		ids[n.Stage] = n.ID
	}
	var edges []Edge
	for _, n := range p.AddNodes {
		contract, _ := DevelopmentContract(n.Stage)
		for _, port := range contract.Inputs {
			var edge Edge
			var err error
			if n.Stage == DevelopmentImplement {
				edge, err = developmentSourceInput(g, p.Source, port.Name)
			} else if port.Name == "assignment" {
				if p.Triage == "" {
					return nil, ErrConflictRepair
				}
				edge = Edge{From: p.Triage, Output: "assignment"}
			} else {
				edge, err = developmentAttemptInput(g, ids, prepare, review.ID, n.Stage, port.Name)
			}
			if err != nil {
				return nil, err
			}
			edge.To, edge.Input, edge.Kind = n.ID, port.Name, Consumes
			edges = append(edges, edge)
		}
	}
	return edges, nil
}

func developmentAttemptInput(g ExecutionGraph, ids map[DevelopmentStage]NodeID, prepare, review NodeID, stage DevelopmentStage, port string) (Edge, error) {
	if port == "submission" && ids[DevelopmentImplement] != "" {
		return Edge{From: ids[DevelopmentImplement], Output: port}, nil
	}
	if port == "submission" && ids[DevelopmentFix] != "" {
		return Edge{From: ids[DevelopmentFix], Output: port}, nil
	}
	if port == "implementation" && stage != DevelopmentFix && ids[DevelopmentFinalize] != "" {
		return Edge{From: ids[DevelopmentFinalize], Output: port}, nil
	}
	return integrationReprepareInput(g, ids, prepare, review, port)
}

func developmentSourceInput(g ExecutionGraph, source NodeID, port string) (Edge, error) {
	for _, edge := range g.Edges {
		if edge.To == source && edge.Kind == Consumes && edge.Input == port {
			return edge, nil
		}
	}
	return Edge{}, ErrDevelopmentExpansion
}
