package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

type ExecutionOperation struct {
	ID, Key, State string
}

// PendingExecutionOperations exposes retained effects to the authenticated
// current claim owner. It does not grant replay or effect-settlement authority.
func (r Root) PendingExecutionOperations(ctx context.Context, q ExecutionRequest) (out []ExecutionOperation, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT operation_id,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, q.Project, q.RunID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var operation ExecutionOperation
			if err = rows.Scan(&operation.ID, &operation.Key, &operation.State); err != nil {
				return err
			}
			out = append(out, operation)
		}
		return rows.Err()
	})
	return out, err
}

// ConfirmProcessOperation records trusted Studio evidence of the original
// native process result after claim transfer. The adapter must authenticate its
// exact Run/call receipt and settled status. This never authorizes another spawn,
// changes the original claim, or releases a different Run's/key's operation.
func (r Root) ConfirmProcessOperation(ctx context.Context, q ExecutionRequest, operation ExecutionOperation, receipt [32]byte) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if !q.ResumeExisting || !strings.HasPrefix(operation.ID, "process-") || receipt == ([32]byte{}) {
		return ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if r.store.runtime.epoch != q.Epoch {
			return ErrStaleRun
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		return confirmProcessOperation(ctx, tx, q, operation, receipt)
	})
}

func confirmProcessOperation(ctx context.Context, tx *sql.Tx, q ExecutionRequest, operation ExecutionOperation, receipt [32]byte) error {
	var raw []byte
	var key, state string
	if err := tx.QueryRowContext(ctx, `SELECT claim,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, operation.ID).Scan(&raw, &key, &state); err != nil {
		return err
	}
	var original ExecutionRequest
	if json.Unmarshal(raw, &original) != nil || key != operation.Key || original.Project != q.Project || original.RunID != q.RunID || original.Goal != q.Goal || original.Task != q.Task || original.Node != q.Node || original.ExecutorKey != q.ExecutorKey {
		return ErrStaleRun
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	if state == "settled" {
		var digest []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, operation.ID).Scan(&digest); err != nil {
			return err
		}
		if !equalDigest(digest, receipt) {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_confirmations VALUES(?,?,?,?,?)`, q.Project, q.RunID, operation.ID, receipt[:], canonicalJSON(q)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, operation.ID)
	return err
}
