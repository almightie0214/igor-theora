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

type PendingToolOperation struct {
	RunID     string
	Operation ExecutionOperation
}

type ConfirmToolOperationCommand struct {
	Project    ProjectKey
	CommandID  string
	RunID      string
	Operation  ExecutionOperation
	Receipt    [32]byte
	NotStarted bool
}

type ToolOperationConfirmation struct {
	Operation ExecutionOperation
	Receipt   [32]byte
	Replayed  bool
}

// PendingToolOperations is a trusted composition query for pre-admission
// reconciliation. It exposes retained operation identity but no claim token or
// settlement authority; ConfirmToolOperation still requires exact evidence.
func (r Root) PendingToolOperations(ctx context.Context, project ProjectKey) (out []PendingToolOperation, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	if blank(project) {
		return nil, ErrNotFound
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT run_id,operation_id,effect_key,state FROM flow_execution_operations WHERE project=? AND state!='settled' AND (operation_id LIKE 'process-%' OR operation_id LIKE 'file-%' OR operation_id IN ('seal-submission','finalize')) ORDER BY run_id,operation_id`, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item PendingToolOperation
			if err = rows.Scan(&item.RunID, &item.Operation.ID, &item.Operation.Key, &item.Operation.State); err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

// ConfirmToolOperation records trusted Studio evidence of the original
// native Tool result without minting execution authority. Trusted composition
// authenticates the exact Run/call receipt or no-intent observation before calling.
// Pause, scope withdrawal and capacity do not prevent settlement; the command
// cannot authorize another spawn or release a different operation.
func (r Root) ConfirmToolOperation(ctx context.Context, c ConfirmToolOperationCommand) (ToolOperationConfirmation, error) {
	var out ToolOperationConfirmation
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if blank(c.RunID) || !toolOperationID(c.Operation.ID) || c.Receipt == ([32]byte{}) {
		return out, ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("confirm_tool_operation", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if found {
			out.Replayed = true
			return nil
		}
		if err = confirmToolOperation(ctx, tx, c); err != nil {
			return err
		}
		out = ToolOperationConfirmation{Operation: c.Operation, Receipt: c.Receipt}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.RunID, c.RunID, digest, out)
	})
	return out, err
}

func toolOperationID(id string) bool {
	return strings.HasPrefix(id, "process-") || strings.HasPrefix(id, "file-") || id == "seal-submission" || id == "finalize"
}

func confirmToolOperation(ctx context.Context, tx *sql.Tx, c ConfirmToolOperationCommand) error {
	var raw []byte
	var key, state string
	if err := tx.QueryRowContext(ctx, `SELECT claim,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, c.Project, c.RunID, c.Operation.ID).Scan(&raw, &key, &state); err != nil {
		return err
	}
	var original ExecutionRequest
	if json.Unmarshal(raw, &original) != nil || key != c.Operation.Key || original.Project != c.Project || original.RunID != c.RunID {
		return ErrStaleRun
	}
	if err := validateToolOperationStart(ctx, tx, original, c.NotStarted); err != nil {
		return err
	}
	if err := validateResourceCoverage(original.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	if state == "settled" {
		var digest []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id=?`, c.Project, c.RunID, c.Operation.ID).Scan(&digest); err != nil {
			return err
		}
		if !equalDigest(digest, c.Receipt) {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if state != "active" && state != "unknown" {
		return ErrInvalidResult
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_confirmations VALUES(?,?,?,?,?)`, c.Project, c.RunID, c.Operation.ID, c.Receipt[:], canonicalJSON(c)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id=?`, c.Project, c.RunID, c.Operation.ID)
	return err
}

func validateToolOperationStart(ctx context.Context, tx *sql.Tx, original ExecutionRequest, notStarted bool) error {
	if !notStarted {
		return nil
	}
	var currentEpoch int64
	if err := tx.QueryRowContext(ctx, `SELECT max(epoch) FROM flow_epochs`).Scan(&currentEpoch); err != nil {
		return err
	}
	if original.Epoch >= currentEpoch {
		return ErrOperationOwnerActive
	}
	return nil
}
