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
// policy, inputs, WorkUnit identity, resources and budget provenance remain intact.
func prepareResumedClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scope ExecutionScopeReceipt, rt *runtimeState) (ExecutionRequest, bool, error) {
	return prepareEligibleResumedClaim(ctx, tx, c, scope, rt, func(ExecutionRequest) bool { return true })
}

func prepareEligibleResumedClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scope ExecutionScopeReceipt, rt *runtimeState, eligible func(ExecutionRequest) bool) (ExecutionRequest, bool, error) {
	requests, err := resumableClaims(ctx, tx, c, scope, rt)
	if err != nil {
		return ExecutionRequest{}, false, err
	}
	i := slices.IndexFunc(requests, eligible)
	if i < 0 {
		return ExecutionRequest{}, false, nil
	}
	q := requests[i]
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
	holds, err := loadActiveExecutionHolds(ctx, tx, c.Project)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.evidence FROM flow_execution_records r JOIN flow_events e ON e.project=r.project AND e.run_id=r.id
 JOIN flow_current_workflows current ON current.project=r.project AND current.workflow_id=r.workflow_id
 WHERE r.project=? AND r.state='running'
	AND NOT EXISTS(SELECT 1 FROM flow_execution_operations operation WHERE operation.project=r.project AND operation.run_id=r.id AND operation.state!='settled')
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
	var running bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_records r JOIN flow_work_progress p ON p.project=r.project AND p.current_execution=r.id WHERE r.project=? AND r.id=? AND r.state='running')`, q.Project, q.RunID).Scan(&running); err != nil {
		return err
	}
	if !running {
		return ErrStaleRun
	}
	var err error
	if _, err = tx.ExecContext(ctx, `UPDATE flow_claims SET epoch=?,claim_token=?,lease_duration_ns=?,lease_observed_utc=? WHERE project=? AND run_id=? AND state='active'`, q.Epoch, q.ClaimToken, int64(p.LeaseDuration), now.UTC().Format(time.RFC3339Nano), q.Project, q.RunID); err != nil {
		return err
	}
	return persistCurrentExecution(ctx, tx, q)
}
