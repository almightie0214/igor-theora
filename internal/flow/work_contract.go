package flow

// Stage requirements are Flow's graph contract. Crew resolves the employee and
// Role/Tool ceiling; Studio determines the implemented broker schema.
func graphWorkContract(g ExecutionGraph, n Node) WorkContract {
	w := WorkContract{}
	if g.Development != nil {
		w.IntegrationGitTargetKey = g.Development.IntegrationGitTargetKey
	}
	if n.ConflictAnalysis != nil || n.PrerequisiteAnalysis != nil {
		w.Kind, w.Role, w.Output = "analysis", "maestro-conductor", "repair_proposal"
		if n.ConflictAnalysis != nil {
			w.BudgetReference = n.ConflictAnalysis.BudgetReference
		} else if g.Development != nil && g.Development.ConflictAnalysis != nil {
			w.BudgetReference = g.Development.ConflictAnalysis.BudgetReference
		}
		return w
	}
	if n.ReviewTriage != nil {
		w.Kind = "deterministic"
		return w
	}
	if n.PrerequisiteWork != nil {
		w.Kind, w.Role, w.Output = "agent", n.PrerequisiteWork.Role, "implementation_result"
		return w
	}
	if g.Development != nil {
		for _, stage := range g.Development.Nodes {
			if stage.ID == n.ID {
				stageWork := developmentWorkContract(stage.Stage)
				stageWork.IntegrationGitTargetKey = w.IntegrationGitTargetKey
				return stageWork
			}
		}
	}
	w.Kind = "executor"
	return w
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
