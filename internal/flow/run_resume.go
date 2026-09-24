package flow

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"
)

// Transfer only an expired owner at the existing Project claim boundary. Original
// policy, inputs, Node identity, resources and budget provenance remain intact.
func prepareResumedClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scope ExecutionScopeReceipt, rt *runtimeState) (ExecutionRequest, bool, error) {
	requests, err := resumableClaims(ctx, tx, c, scope, rt)
	if err != nil || len(requests) == 0 {
		return ExecutionRequest{}, false, err
	}
	q := requests[0]
	active, err := activeExecutionSlots(ctx, tx, "", q.RunID, rt.epoch)
	if err != nil {
		return ExecutionRequest{}, false, err
	}
	if active >= rt.policy.Capacity {
		return ExecutionRequest{}, false, nil
	}
	policy, err := loadExecutionPolicy(ctx, tx, c.Project, 0)
	if err != nil {
		return ExecutionRequest{}, false, err
	}
	projectActive, err := activeExecutionSlots(ctx, tx, c.Project, q.RunID, rt.epoch)
	if err != nil {
		return ExecutionRequest{}, false, err
	}
	if projectActive >= policy.Limits.Concurrency {
		return ExecutionRequest{}, false, nil
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return q, false, err
	}
	q.Epoch, q.ClaimToken = rt.epoch, hex.EncodeToString(entropy[:])
	return q, true, nil
}

// resumableClaims projects the same expired owners that Project claim may
// transfer, without minting a new epoch/token or changing their durable state.
func resumableClaims(ctx context.Context, tx *sql.Tx, c ClaimCommand, scope ExecutionScopeReceipt, rt *runtimeState) ([]ExecutionRequest, error) {
	holds, err := loadProjectExecutionHolds(ctx, tx, c.Project)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.evidence FROM flow_runs r JOIN flow_events e ON e.project=r.project AND e.run_id=r.id
 WHERE r.project=? AND r.state='running'
 AND NOT EXISTS(SELECT 1 FROM flow_integration_intents intent WHERE intent.project=r.project AND intent.run_id=r.id
 AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements settlement WHERE settlement.intent=intent.identity))
 AND e.sequence=(SELECT MAX(x.sequence) FROM flow_events x WHERE x.project=r.project AND x.run_id=r.id
 AND json_extract(x.evidence,'$.Request.RunID')=r.id) ORDER BY r.id`, c.Project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExecutionRequest
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var receipt ClaimReceipt
		if err := json.Unmarshal(raw, &receipt); err != nil {
			return nil, err
		}
		if receipt.Request == nil {
			return nil, ErrStaleRun
		}
		q := *receipt.Request
		if c.Goal != "" && c.Goal != q.Goal {
			continue
		}
		if q.Epoch == rt.epoch && rt.policy.Now().Before(rt.deadlines[q.RunID]) {
			continue
		}
		if !slices.Contains(scope.Members, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
			continue
		}
		target := ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}
		if len(effectiveExecutionHolds(target, holds)) != 0 {
			continue
		}
		q.ResumeExisting = true
		out = append(out, q)
	}
	return out, rows.Err()
}
func persistResumedClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest, p RuntimePolicy, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE flow_runs SET epoch=?,claim_token=? WHERE project=? AND id=? AND state='running' `, q.Epoch, q.ClaimToken, q.Project, q.RunID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStaleRun
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_slots SET epoch=?,claim_token=?,lease_duration_ns=?,lease_observed_utc=? WHERE project=? AND run_id=? AND state='active'`, q.Epoch, q.ClaimToken, int64(p.LeaseDuration), now.UTC().Format(time.RFC3339Nano), q.Project, q.RunID); err != nil {
		return err
	}
	return nil
}

// CurrentCallOrigin is a trusted composition query. Only current Flow authority
// supplies epoch/token for a new invocation; an old dispatch retains its binding.
func (r Root) CurrentCallOrigin(ctx context.Context, project ProjectKey, run string) (out ReserveCallCommand, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	out.Project, out.RunID = project, run
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT epoch,claim_token FROM flow_runs WHERE project=? AND id=? AND state='running'`, project, run).Scan(&out.Epoch, &out.ClaimToken); err != nil {
			return err
		}
		return r.store.validateCallOrigin(ctx, tx, out)
	})
	return
}
