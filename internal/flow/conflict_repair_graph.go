package flow

import "encoding/hex"

func buildConflictRepair(b GoalBundle, g WorkflowSpecification, s DevelopmentExpansionSnapshot, analysis WorkID, m ConflictRepairMaterial) (GoalBundle, DevelopmentExpansionPlan, error) {
	c := m.Command
	nodes := make(map[WorkID]DevelopmentExpansionWork)
	for _, node := range s.Units {
		nodes[node.ID] = node
	}
	source := nodes[m.Source.WorkUnit]
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(c.Digest[:]), Source: source.ID, WorkflowRun: g.WorkflowRun, TaskState: TaskActive, ReplaceReason: "conflict_repaired"}
	if c.Action != ConflictReprepare {
		p.Triage = WorkID(p.Identity + "/triage")
		p.Required = sortValues(s.Required)
		next, err := buildDevelopmentRevision(b, g, c.Task, DevelopmentExpansionApplication{Plan: p}, &m)
		return next, p, err
	}
	replaced, err := developmentReplacement(s, nodes, source.ID)
	if err != nil {
		return b, p, err
	}
	p.ReplaceUnits = replaced
	p.AddUnits, p.AddEdges, err = developmentOperationalAttempt(p.Identity, source.Round, source.BranchID)
	if err != nil {
		return b, p, err
	}
	// The parked conflict is historical, not a successful control predecessor. A
	// reprepare is gated directly by the accepted common Investigation. Fix instead
	// receives a real fix_assignment from the existing deterministic triage runner.
	p.AddEdges = append([]WorkDependency{{From: analysis, To: p.AddUnits[0].ID, Kind: RequiresSuccess}}, p.AddEdges...)
	p.Required = developmentCompletion(s.Required, replaced, p.AddUnits[len(p.AddUnits)-1].ID)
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

func validateRepairReplacement(g WorkflowSpecification, p DevelopmentExpansionPlan, analysis WorkID) error {
	// Analysis added completion wait edges. Exclude exactly that authenticated
	// control source; all other external dependency boundaries still fail closed.
	var edges []WorkDependency
	for _, edge := range g.Requirements {
		if edge.From == analysis && edge.Kind == RequiresSuccess {
			continue
		}
		edges = append(edges, edge)
	}
	g.Requirements = edges
	return validateDevelopmentReplacementBindings(g, p)
}

func developmentAttemptBindings(g WorkflowSpecification, p DevelopmentExpansionPlan, prepare WorkID) ([]WorkDependency, error) {
	ids := make(map[DevelopmentStage]WorkID)
	review, ok := integrationAttemptStage(g, prepare, DevelopmentReview)
	if !ok {
		return nil, ErrConflictRepair
	}
	for _, n := range p.AddUnits {
		ids[n.Stage] = n.ID
	}
	var edges []WorkDependency
	for _, n := range p.AddUnits {
		contract, _ := DevelopmentContract(n.Stage)
		for _, port := range contract.Inputs {
			var edge WorkDependency
			var err error
			if n.Stage == DevelopmentImplement {
				edge, err = developmentSourceInput(g, p.Source, port.Name)
			} else if port.Name == "assignment" {
				if p.Triage == "" {
					return nil, ErrConflictRepair
				}
				edge = WorkDependency{From: p.Triage, Output: "assignment"}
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

func developmentAttemptInput(g WorkflowSpecification, ids map[DevelopmentStage]WorkID, prepare, review WorkID, stage DevelopmentStage, port string) (WorkDependency, error) {
	if port == "submission" && ids[DevelopmentImplement] != "" {
		return WorkDependency{From: ids[DevelopmentImplement], Output: port}, nil
	}
	if port == "submission" && ids[DevelopmentFix] != "" {
		return WorkDependency{From: ids[DevelopmentFix], Output: port}, nil
	}
	if port == "implementation" && stage != DevelopmentFix && ids[DevelopmentFinalize] != "" {
		return WorkDependency{From: ids[DevelopmentFinalize], Output: port}, nil
	}
	return integrationReprepareInput(g, ids, prepare, review, port)
}

func developmentSourceInput(g WorkflowSpecification, source WorkID, port string) (WorkDependency, error) {
	for _, edge := range g.Requirements {
		if edge.To == source && edge.Kind == Consumes && edge.Input == port {
			return edge, nil
		}
	}
	return WorkDependency{}, ErrDevelopmentExpansion
}
