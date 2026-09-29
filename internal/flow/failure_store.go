package flow

import (
	"context"
	"database/sql"
	"time"
)

// The immutable executor payload retains its command digest. Flow records its
// own settlement decision alongside it so history never uses a later Node reason.
type settledRunResult struct {
	SettleCommand
	DecisionReason string
}

func persistResult(ctx context.Context, tx *sql.Tx, c SettleCommand, q ExecutionRequest, n Node, digest [32]byte, payload SettleCommand) (failureDecision, error) {
	var used int
	err := tx.QueryRowContext(ctx, "SELECT retry_count FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", c.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node).Scan(&used)
	if err != nil {
		return failureDecision{}, err
	}
	projection, err := tokenRecoveryProjection(ctx, tx, c)
	if err != nil {
		return failureDecision{}, err
	}
	d, err := decideFailure(projection, *n.Policy, used)
	if err != nil {
		return d, err
	}
	if d.Node == NodeSucceeded {
		return d, persistSuccess(ctx, tx, c, q, digest, payload)
	}
	payload.CommandID = c.CommandID
	reason := d.Reason
	if c.Reason == "integration_conflict" && payload.Class == "success" {
		reason = c.Reason
	}
	_, err = tx.ExecContext(ctx, "UPDATE flow_runs SET state=?,result_id=?,result_digest=?,result=?,checkpoint=? WHERE project=? AND id=?", d.Run, c.ResultID, digest[:], canonicalJSON(settledRunResult{payload, reason}), c.Checkpoint, c.Project, c.RunID)
	if err != nil {
		return d, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE flow_nodes SET state=?,reason=?,retry_count=?,retry_delay_ns=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", d.Node, canonicalJSON([]DecisionReason{{Code: d.Reason}}), d.RetryCount, int64(d.Delay), c.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node)
	if err != nil {
		return d, err
	}
	if err := persistFailureOccupancy(ctx, tx, c, q, d.Quarantine); err != nil {
		return d, err
	}
	if err := persistCurrentResult(ctx, tx, c); err != nil {
		return d, err
	}
	return d, persistWorkInterruption(ctx, tx, q, payload, digest)
}

func persistFailureOccupancy(ctx context.Context, tx *sql.Tx, c SettleCommand, q ExecutionRequest, quarantine bool) error {
	sqlText := "DELETE FROM flow_claims WHERE project=? AND run_id=? AND epoch=? AND claim_token=?"
	if quarantine {
		sqlText = "UPDATE flow_claims SET state='quarantined' WHERE project=? AND run_id=? AND epoch=? AND claim_token=?"
	} else if err := restoreDevelopmentHandoff(ctx, tx, q); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, sqlText, c.Project, c.RunID, c.Epoch, c.ClaimToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 1 {
		return err
	}
	observed, err := executionObserved(ctx, tx, c.Project, c.RunID)
	if err == nil && !observed {
		return ErrStaleRun
	}
	return err
}

func persistWorkInterruption(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, digest [32]byte) error {
	if c.Prerequisite != nil {
		if err := persistPrerequisiteBlock(ctx, tx, q, c); err != nil {
			return err
		}
	}
	return persistInvestigationSource(ctx, tx, q, c, digest)
}

// A durable delay is a duration, not a wall-clock deadline. A new epoch starts
// a conservative full wait on first observation without consuming another retry.
func (rt *runtimeState) observeRetries(s *DecisionSnapshot) {
	now := rt.policy.Now()
	for id, n := range s.Nodes {
		if n.State != NodePending || n.RetryNotBefore == 0 {
			continue
		}
		deadline, ok := rt.retries[n.retryRun]
		if !ok {
			deadline = now.Add(n.RetryNotBefore)
			rt.retries[n.retryRun] = deadline
		}
		n.RetryNotBefore = 0
		if now.Before(deadline) {
			n.RetryNotBefore = time.Nanosecond
		}
		s.Nodes[id] = n
	}
}

func (rt *runtimeState) nextRetryDelay(s DecisionSnapshot) time.Duration {
	now := rt.policy.Now()
	var next time.Duration
	for _, node := range s.Nodes {
		if node.State != NodePending || node.RetryNotBefore == 0 {
			continue
		}
		remaining := rt.retries[node.retryRun].Sub(now)
		if remaining > 0 && (next == 0 || remaining < next) {
			next = remaining
		}
	}
	return next
}

func (rt *runtimeState) observeNodeRetryAfter(out *RuntimeQuery) {
	now := rt.policy.Now()
	for id, node := range out.Snapshot.Nodes {
		if node.State != NodePending || node.RetryNotBefore == 0 {
			continue
		}
		evidence := out.Nodes[id]
		if remaining := rt.retries[node.retryRun].Sub(now); remaining > 0 {
			evidence.RetryAfter = remaining
		}
		out.Nodes[id] = evidence
	}
}
