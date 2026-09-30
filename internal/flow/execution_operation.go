package flow

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"reflect"
)

var ErrOperationReplayed = errors.New("execution operation already reserved; reconcile its original effect")
var ErrOperationProtected = errors.New("execution operation resource protected")
var ErrOperationOwnerActive = errors.New("execution operation owner may still be active")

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
		if err := r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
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
		if processExecutionOperationID(id) {
			if err := validateExecutionProcessAvailable(ctx, tx, q, key); err != nil {
				return err
			}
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

// ValidateExecutionOperation requires the exact current claim and active effect
// reservation. A dormant repository OperationKey cannot authorize Git metadata
// access. Studio releases this read transaction before performing its effect.
func (r Root) ValidateExecutionOperation(ctx context.Context, q ExecutionRequest, id, key string) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
			return err
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		var raw []byte
		var effect, state string
		if err := tx.QueryRowContext(ctx, `SELECT claim,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, id).Scan(&raw, &effect, &state); err != nil {
			return err
		}
		if state != "active" || effect != key || !bytes.Equal(raw, canonicalJSON(q)) {
			return ErrOperationProtected
		}
		return validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}})
	})
}

func executionOperationAvailable(ctx context.Context, tx *sql.Tx, q ExecutionRequest, key string) (bool, error) {
	if blocked, err := preservedSourceResourceBlocked(ctx, tx, ExecutionResources{EffectKeys: []string{key}, OperationKeys: []string{key}}); err != nil || blocked {
		return false, err
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations o WHERE o.effect_key=? AND `+executionOperationLocalHold, key).Scan(&count); err != nil || count != 0 {
		return false, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM flow_execution_resources r,json_each(r.resources,'$.EffectKeys') effect
 WHERE (r.project!=? OR r.run_id!=?) AND effect.value=?)`, q.Project, q.RunID, key).Scan(&count); err != nil {
		return false, err
	}
	return count == 0, nil
}

// ValidateExecutionOperationAvailable rechecks an already-claimed writer just
// before a file effect. OperationKeys are dormant authority, so an earlier claim
// may remain live while a sibling process later acquires the shared key.
func (r Root) ValidateExecutionOperationAvailable(ctx context.Context, q ExecutionRequest, key string) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
			return err
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		available, err := executionOperationAvailable(ctx, tx, q, key)
		if err != nil {
			return err
		}
		if !available {
			return ErrOperationProtected
		}
		return nil
	})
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
