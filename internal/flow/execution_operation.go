package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

var ErrOperationReplayed = errors.New("execution operation already reserved; reconcile its original effect")

// ReserveExecutionOperation reserves one actual shared effect for an exact live
// claim. false means contention and no reservation or effect. A repeated acquired
// identity never grants a second dispatch, including after restart or settlement.
func (r Root) ReserveExecutionOperation(ctx context.Context, q ExecutionRequest, id, key string) (acquired bool, err error) {
	if r.store == nil {
		return false, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(q.Project, id); err != nil {
		return false, err
	}
	if err = validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return false, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateCallOrigin(ctx, tx, ReserveCallCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
			return err
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, id).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrOperationReplayed
		}
		available, err := executionOperationAvailable(ctx, tx, q, key)
		if err != nil || !available {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_execution_operations VALUES(?,?,?,?,?,'active')`, q.Project, q.RunID, id, key, canonicalJSON(q))
		acquired = err == nil
		return err
	})
	return acquired && err == nil, err
}

func executionOperationAvailable(ctx context.Context, tx *sql.Tx, q ExecutionRequest, key string) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE effect_key=? AND state!='settled'`, key).Scan(&count); err != nil || count != 0 {
		return false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT resources FROM flow_execution_resources WHERE project!=? OR run_id!=?`, q.Project, q.RunID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		var scope ExecutionResources
		if err := json.Unmarshal(raw, &scope); err != nil {
			return false, err
		}
		if sortContains(scope.EffectKeys, key) {
			return false, nil
		}
	}
	return true, rows.Err()
}

// SettleExecutionOperation accepts trusted executor evidence after it has joined
// the effect. Expiry alone cannot release a hold, and unknown cannot be silently
// promoted to settled. The original exact claim must still own the active Run.
func (r Root) SettleExecutionOperation(ctx context.Context, q ExecutionRequest, id string, settled bool) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	wanted := "unknown"
	if settled {
		wanted = "settled"
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var raw []byte
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT claim,state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, id).Scan(&raw, &state); err != nil {
			return err
		}
		if !reflect.DeepEqual(raw, canonicalJSON(q)) {
			return ErrStaleRun
		}
		if state == wanted {
			return nil
		}
		if state != "active" || r.store.runtime.epoch != q.Epoch {
			return ErrStaleRun
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state=? WHERE project=? AND run_id=? AND operation_id=?`, wanted, q.Project, q.RunID, id)
		return err
	})
}
