package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Recover is runtime maintenance under the caller's exclusive runtime lock.
// Only old owners and expired monotonic leases are revoked; terminal history
// is never replayed. Unknown effects retain their capacity fence.
func (r Root) Recover(ctx context.Context) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	rt := &r.store.runtime
	if rt.epoch == 0 {
		return ErrRuntimeUnavailable
	}
	var recovered []recoveryRun
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		var err error
		recovered, err = recoverRuns(ctx, tx, *rt)
		return err
	})
	if err != nil {
		return err
	}
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	for _, run := range recovered {
		delete(rt.deadlines, run.q.RunID)
		if run.decision.Delay > 0 {
			rt.retries[run.q.RunID] = rt.policy.Now().Add(run.decision.Delay)
		}
	}
	return nil
}

type recoveryRun struct {
	q        ExecutionRequest
	used     int
	decision failureDecision
}

func recoveryCandidates(ctx context.Context, tx *sql.Tx, rt runtimeState) ([]recoveryRun, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.project,r.id,r.epoch,r.claim_token,r.graph_id,t.graph_revision,r.node_id,r.fixed_policy,r.replay_class,t.goal_id,t.id,n.retry_count
 FROM flow_runs r JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision AND n.id=r.node_id
 WHERE r.state='running' AND NOT EXISTS(SELECT 1 FROM flow_run_call_waits w WHERE w.project=r.project AND w.run_id=r.id ) ORDER BY r.project,r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recoveryRun
	now := rt.policy.Now()
	for rows.Next() {
		var run recoveryRun
		var policy []byte
		q := &run.q
		if err = rows.Scan(&q.Project, &q.RunID, &q.Epoch, &q.ClaimToken, &q.ExecutionGraph.ID, &q.ExecutionGraph.Revision, &q.Node, &policy, &q.ReplayClass, &q.Goal, &q.Task, &run.used); err != nil {
			return nil, err
		}
		if q.Epoch == rt.epoch {
			deadline, ok := rt.deadlines[q.RunID]
			if !ok {
				return nil, &IntegrityError{Detail: "active Run lacks monotonic lease"}
			}
			if now.Before(deadline) {
				continue
			}
		}
		if err = json.Unmarshal(policy, &q.Policy); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func recoverRuns(ctx context.Context, tx *sql.Tx, rt runtimeState) ([]recoveryRun, error) {
	runs, err := recoveryCandidates(ctx, tx, rt)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		run := &runs[i]
		c := SettleCommand{Class: "retryable_failure", EffectState: "unknown", ReplayClass: run.q.ReplayClass}
		unresolved, callErr := unresolvedCalls(ctx, tx, run.q.Project, run.q.RunID)
		if callErr != nil {
			return nil, callErr
		}
		if c.ReplayClass == ReplaySideEffectFree && !unresolved {
			c.EffectState = "settled"
		}
		if err = quarantineRunCalls(ctx, tx, run.q.Project, run.q.RunID); err != nil {
			return nil, err
		}
		run.decision, err = decideFailure(c, run.q.Policy, run.used)
		if err != nil {
			return nil, err
		}
		run.decision.Run = "interrupted"
		if err = persistInterruption(ctx, tx, *run); err != nil {
			return nil, err
		}
	}
	// Compute projections after all fences and Nodes have their final state.
	for _, run := range runs {
		if err = settleProjections(ctx, tx, run.q, rt.policy.Capacity); err != nil {
			return nil, err
		}
	}
	return runs, nil
}

func persistInterruption(ctx context.Context, tx *sql.Tx, run recoveryRun) error {
	q, d := run.q, run.decision
	if _, err := tx.ExecContext(ctx, "UPDATE flow_runs SET state='interrupted' WHERE project=? AND id=? AND state='running'", q.Project, q.RunID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE flow_nodes SET state=?,reason=?,retry_count=?,retry_delay_ns=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", d.Node, canonicalJSON([]DecisionReason{{Code: d.Reason}}), d.RetryCount, int64(d.Delay), q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node); err != nil {
		return err
	}
	text := "DELETE FROM flow_slots WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='active'"
	if d.Quarantine {
		text = "UPDATE flow_slots SET state='quarantined' WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='active'"
	}
	result, err := tx.ExecContext(ctx, text, q.Project, q.RunID, q.Epoch, q.ClaimToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return &IntegrityError{Detail: "interrupted Run lacks active slot"}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO flow_events(project,schema_version,entity_id,run_id,evidence) VALUES(?,1,?,?,?)", q.Project, q.Node, q.RunID, canonicalJSON(struct {
		Epoch  int64
		State  string
		Reason string
	}{q.Epoch, "interrupted", d.Reason}))
	return err
}
