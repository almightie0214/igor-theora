package flow

import (
	"context"
	"database/sql"
)

// Admission receipts are not evergreen dispatch authority. Recheck the live
// source branch and effects before Claim, including after Bridge recovery.
func validateConflictAnalysisClaim(ctx context.Context, tx *sql.Tx, task Task, project ProjectKey, node NodeID) error {
	for _, definition := range task.Graph.Nodes {
		if definition.ID != node || definition.ConflictAnalysis == nil {
			continue
		}
		m := definition.ConflictAnalysis
		q := ExecutionRequest{Project: project, Goal: m.Source.Goal, Task: task.ID}
		_, g, s, err := loadDevelopmentSnapshot(ctx, tx, q, 1)
		if err != nil {
			return err
		}
		if err := validateAnalysisSource(m.Source, g, s); err != nil {
			return err
		}
		return validateAnalysisEffects(ctx, tx, m.Source, g)
	}
	return nil
}
