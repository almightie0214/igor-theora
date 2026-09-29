package flow

import (
	"context"
	"database/sql"
	"time"
)

// The immutable executor payload retains its command digest. Flow records its
// own settlement decision alongside it so history never uses a later WorkUnit reason.
type settledRunResult struct {
	SettleCommand
	DecisionReason string
}

func persistResult(ctx context.Context, tx *sql.Tx, c SettleCommand, q ExecutionRequest, n WorkUnit, digest [32]byte, payload SettleCommand) (failureDecision, error) {
	var used int
	err := tx.QueryRowContext(ctx, "SELECT retry_count FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?", c.Project, q.WorkflowRun, q.WorkUnit).Scan(&used)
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
	if d.WorkUnit == WorkSucceeded {
		return d, persistSuccess(ctx, tx, c, q, digest, payload)
	}
	payload.CommandID = c.CommandID
	reason := d.Reason
	if c.Reason == "integration_conflict" && payload.Class == "success" {
		reason = c.Reason
	}
	if err = persistAcceptedWorkResult(ctx, tx, c, digest, reason); err != nil {
		return d, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE flow_work_progress SET state=?,reason=?,retry_count=?,retry_delay_ns=? WHERE project=? AND workflow_id=?  AND id=?", d.WorkUnit, canonicalJSON([]DecisionReason{{Code: d.Reason}}), d.RetryCount, int64(d.Delay), c.Project, q.WorkflowRun, q.WorkUnit)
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
	for id, n := range s.Units {
		if n.State != WorkPending || n.RetryNotBefore == 0 {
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
		s.Units[id] = n
	}
}

func (rt *runtimeState) nextRetryDelay(s DecisionSnapshot) time.Duration {
	now := rt.policy.Now()
	var next time.Duration
	for _, node := range s.Units {
		if node.State != WorkPending || node.RetryNotBefore == 0 {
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
	for id, node := range out.Snapshot.Units {
		if node.State != WorkPending || node.RetryNotBefore == 0 {
			continue
		}
		evidence := out.Units[id]
		if remaining := rt.retries[node.retryRun].Sub(now); remaining > 0 {
			evidence.RetryAfter = remaining
		}
		out.Units[id] = evidence
	}
}

// Flow accepts the sealed observation by reference. Original payload bytes have
// one immutable owner; the acceptance records only Flow's business decision.
func persistAcceptedWorkResult(ctx context.Context, tx *sql.Tx, c SettleCommand, digest [32]byte, reason string) error {
	if len(c.Checkpoint) != 0 {
		if err := persistExecutionCheckpoint(ctx, tx, c.Project, c.RunID, c.Checkpoint); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_work_results VALUES(?,?,?,?,?)`, c.Project, c.RunID, digest[:], reason, c.CommandID)
	return err
}
