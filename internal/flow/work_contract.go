package flow

// Stage requirements are Flow's graph contract. Crew resolves the employee and
// Role/Tool ceiling; Studio determines the implemented broker schema.
func graphWorkContract(g WorkflowSpecification, n WorkUnit) WorkContract {
	w := WorkContract{MainIntegration: WorkUsesMainIntegration(g, n.ID)}
	if g.Development != nil {
		w.IntegrationGitTargetKey = g.Development.IntegrationGitTargetKey
	}
	if n.Investigation != nil {
		w.Kind, w.Role, w.Output = "investigation", "maestro-conductor", "repair_proposal"
		if g.Development != nil && g.Development.ConflictAnalysis != nil {
			w.BudgetReference = g.Development.ConflictAnalysis.BudgetReference
		}
		return w
	}
	if n.ReviewTriage != nil {
		w.Kind = "deterministic"
		return w
	}
	if g.Development != nil {
		for _, stage := range g.Development.Units {
			if stage.ID == n.ID {
				stageWork := developmentWorkContract(stage.Stage)
				stageWork.IntegrationGitTargetKey = w.IntegrationGitTargetKey
				stageWork.MainIntegration = w.MainIntegration
				return stageWork
			}
		}
	}
	w.Kind = "executor"
	return w
}

func developmentWorkContract(stage DevelopmentStage) WorkContract {
	d, err := developmentDefinition(stage)
	if err != nil {
		return WorkContract{}
	}
	return d.Work
}

func materialWorkContract(m ClaimMaterial) (WorkContract, error) {
	w := m.Work
	if w.Stage != DevelopmentFix {
		return w, nil
	}
	if input, ok := m.Inputs["assignment"]; ok {
		a, err := DecodeFixAssignment(input.Payload)
		if err != nil {
			return w, err
		}
		if a.Mode == OriginalImplementerResume {
			w.Role, w.Output, w.RoleSourceRun = "", "", a.Lineage.PreviousExecution
		}
	}
	return w, nil
}
