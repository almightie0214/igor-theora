package flow

import (
	"context"
	"database/sql"
)

func activatePrerequisiteNodes(ctx context.Context, tx *sql.Tx, source PrerequisiteSource, applied PrerequisiteReceipt, capacity int) error {
	q := ExecutionRequest{Project: source.Project, Goal: source.Goal, Task: source.Task, Node: source.Node, RunID: source.Run}
	_, g, _, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return err
	}
	for _, id := range []NodeID{source.Node, applied.Node} {
		result, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=? AND state='parked'`, canonicalJSON([]DecisionReason{{Code: "prerequisite_dependencies_restored"}}), source.Project, g.Revision.ID, g.Revision.Revision, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			if err != nil {
				return err
			}
			return ErrPrerequisite
		}
	}
	q.ExecutionGraph = g.Revision
	return settleProjections(ctx, tx, q, capacity)
}
