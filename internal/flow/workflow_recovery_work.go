package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// QueryTaskCompletionWork returns the current authored executor/Role and exact
// source inputs for explicit recovery planning; it grants no execution claim.
func (r Root) QueryTaskCompletionWork(ctx context.Context, c TaskCompletionRecoveryCommand) (out WorkRequirement, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, Node: c.SourceNode, RunID: c.SourceRun}
		b, g, _, err := loadTaskRecoverySnapshot(ctx, tx, q)
		if err != nil {
			return err
		}
		if g.Revision != c.ExpectedRevision {
			return ErrRevisionConflict
		}
		q.TaskGraph, q.ExecutionGraph = b.Graph, g.Revision
		for _, node := range g.Nodes {
			if node.ID == q.Node {
				q.ExecutorKey = node.ExecutorKey
			}
		}
		var raw []byte
		if err = tx.QueryRowContext(ctx, `SELECT fixed_inputs FROM flow_runs WHERE project=? AND id=? AND node_id=?`, c.Project, c.SourceRun, c.SourceNode).Scan(&raw); err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &q.Inputs); err != nil {
			return err
		}
		out.Request = q
		out.Material, err = readClaimDefinition(ctx, tx, q)
		if err == nil {
			out.Material, err = readClaimInputs(ctx, tx, q, out.Material)
		}
		if err == nil {
			out.Work, err = resolveWorkContract(ctx, tx, q, out.Material)
		}
		return err
	})
	return out, err
}
