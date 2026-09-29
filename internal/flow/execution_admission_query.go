package flow

import (
	"context"
	"database/sql"
)

// These are current owner fences, not a claim or a reconstruction of host
// workspace availability. Reads share QueryExecution's transaction.
func executionAdmission(ctx context.Context, tx *sql.Tx, runtime RuntimeQuery) (map[TaskID][]DecisionReason, error) {
	snapshot, frontier := runtime.Snapshot, runtime.Frontier
	project := snapshot.Bundle.Project
	out := make(map[TaskID][]DecisionReason)
	for _, task := range snapshot.Bundle.Tasks {
		var reasons []DecisionReason
		for _, node := range task.Workflow.Units {
			state := snapshot.Units[node.ID].State
			if nodeTerminal(state) || state == WorkRunning {
				continue
			}
			if !frontier.Units[node.ID].Ready {
				continue
			}
			_, allowed, err := integrationClaimEntry(ctx, tx, task, project, node.ID)
			if err != nil {
				return nil, err
			}
			if !allowed {
				reasons = append(reasons, DecisionReason{Code: "integration_wait", SourceWork: node.ID})
			}
		}
		out[task.ID] = reasons
	}
	return out, nil
}
