package flow

// Stage requirements are Flow's graph contract. Crew resolves the employee and
// Role/Tool ceiling; Studio determines the implemented broker schema.
func graphWorkContract(g ExecutionGraph, n Node) WorkContract {
	if n.ConflictAnalysis != nil || n.PrerequisiteAnalysis != nil {
		return WorkContract{Kind: "analysis", Role: "maestro-conductor", Output: "repair_proposal"}
	}
	if n.ReviewTriage != nil {
		return WorkContract{Kind: "deterministic"}
	}
	if n.PrerequisiteWork != nil {
		return WorkContract{Kind: "agent", Role: n.PrerequisiteWork.Role, Output: "implementation_result"}
	}
	if g.Development != nil {
		for _, stage := range g.Development.Nodes {
			if stage.ID == n.ID {
				return developmentWorkContract(stage.Stage)
			}
		}
	}
	return WorkContract{Kind: "executor"}
}

func developmentWorkContract(stage DevelopmentStage) WorkContract {
	w := WorkContract{Kind: "deterministic", Stage: stage}
	switch stage {
	case DevelopmentImplement:
		w.Kind, w.Role, w.Output = "agent", "implementer", "implementation_result"
	case DevelopmentReview:
		w.Kind, w.Role, w.Output = "agent", "reviewer", "findings_and_verdict"
	case DevelopmentFix:
		w.Kind, w.Role, w.Output = "agent", "fixer", "revised_artifact"
	}
	return w
}

func materialWorkContract(m ClaimMaterial) (WorkContract, error) {
	w := m.Work
	if w.Stage != DevelopmentFix {
		return w, nil
	}
	if m.Node.ConflictRepair != nil {
		if m.Node.ConflictRepair.Command.Action == ConflictOriginalImplementer {
			a := m.Node.ConflictRepair.Command.Assignment
			if a == nil || a.Lineage.PreviousNodeRun == "" {
				return w, ErrInvalidResult
			}
			w.Role, w.Output, w.RoleSourceRun = "", "", a.Lineage.PreviousNodeRun
		}
		return w, nil
	}
	if input, ok := m.Inputs["assignment"]; ok {
		a, err := DecodeFixAssignment(input.Payload)
		if err != nil {
			return w, err
		}
		if a.Mode == OriginalImplementerResume {
			w.Role, w.Output, w.RoleSourceRun = "", "", a.Lineage.PreviousNodeRun
		}
	}
	return w, nil
}
