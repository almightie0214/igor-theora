package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

type ExecutionOperation struct {
	ID, Key, State string
}

type PendingExecutionOperation struct {
	RunID     string
	Operation ExecutionOperation
}

type ConfirmExecutionOperationCommand struct {
	Project    ProjectKey
	CommandID  string
	RunID      string
	Operation  ExecutionOperation
	Receipt    [32]byte
	NotStarted bool
	Source     *ExecutionOperationSource `json:",omitempty"`
}

type ExecutionOperationConfirmation struct {
	Operation ExecutionOperation
	Receipt   [32]byte
	Replayed  bool
}

// PendingExecutionOperations is a trusted composition query for pre-admission
// reconciliation. It exposes retained operation identity but no claim token or
// settlement authority; ConfirmExecutionOperation still requires exact evidence.
func (r Root) PendingExecutionOperations(ctx context.Context, project ProjectKey) (out []PendingExecutionOperation, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	if blank(project) {
		return nil, ErrNotFound
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, pendingExecutionOperationsQuery, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item PendingExecutionOperation
			if err = rows.Scan(&item.RunID, &item.Operation.ID, &item.Operation.Key, &item.Operation.State); err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

// A joined operation can still lack lifecycle acceptance after a stopped Run.
// Keep only its current parked owner visible until the existing owner-result or
// workspace receipt is consumed; completed historical operations stay hidden.
const pendingExecutionOperationsQuery = `SELECT o.run_id,o.operation_id,o.effect_key,o.state
 FROM flow_execution_operations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id
 WHERE o.project=? AND (o.operation_id LIKE 'process-%' OR o.operation_id LIKE 'file-%' OR o.operation_id LIKE 'snapshot-%' OR o.operation_id IN ('workspace','prepare','gate','seal-submission','finalize','handoff-snapshot'))
 AND (o.state!='settled' OR (r.state='suspended'
 AND EXISTS(SELECT 1 FROM flow_work_records n JOIN flow_tasks t ON t.project=n.project AND t.id=n.task_id AND t.workflow_id=n.workflow_id
 WHERE n.project=r.project AND n.workflow_id=r.workflow_id AND n.id=r.work_unit AND n.state='parked')
 AND EXISTS(SELECT 1 FROM flow_claims s WHERE s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token AND s.state='quarantined')
 AND ((o.operation_id='workspace'
 AND NOT EXISTS(SELECT 1 FROM flow_execution_operations x WHERE x.project=o.project AND x.run_id=o.run_id AND x.operation_id!='workspace')
 AND NOT EXISTS(SELECT 1 FROM flow_receipts c WHERE c.project=o.project AND c.command_id='workspace-recovered-'||o.run_id))
 OR (o.operation_id IN ('prepare','finalize','seal-submission') AND NOT EXISTS(SELECT 1 FROM flow_receipts c WHERE c.project=o.project AND c.command_id='operation-result-'||o.run_id))
 OR (o.operation_id='gate' AND NOT EXISTS(SELECT 1 FROM flow_execution_operation_confirmations c WHERE c.project=o.project AND c.run_id=o.run_id AND c.operation_id=o.operation_id)))))
 ORDER BY o.run_id,o.operation_id`

// ConfirmExecutionOperation records trusted Studio evidence of the original
// operation result without minting execution authority. Trusted composition
// authenticates the exact Run/call receipt or no-intent observation before calling.
// Pause, scope withdrawal and capacity do not prevent settlement; the command
// cannot authorize another spawn or release a different operation.
func (r Root) ConfirmExecutionOperation(ctx context.Context, c ConfirmExecutionOperationCommand) (ExecutionOperationConfirmation, error) {
	var out ExecutionOperationConfirmation
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if blank(c.RunID) || !recoverableExecutionOperationID(c.Operation.ID) || c.Receipt == ([32]byte{}) {
		return out, ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := executionOperationConfirmationDigest(c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if found {
			out.Replayed = true
			return nil
		}
		if err = confirmExecutionOperation(ctx, tx, c); err != nil {
			return err
		}
		out = ExecutionOperationConfirmation{Operation: c.Operation, Receipt: c.Receipt}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.RunID, c.RunID, digest, out)
	})
	return out, err
}

// Observations are first-acceptance preconditions, not the identity of a
// completed receipt. Refreshing state or runtime epoch must not change replay;
// changing the original claim, operation, receipt or no-intent fact must.
func executionOperationConfirmationDigest(c ConfirmExecutionOperationCommand) [32]byte {
	c.Operation.State = ""
	if c.Source != nil {
		c.Source = &ExecutionOperationSource{Request: c.Source.Request, Operation: c.Operation}
	}
	return commandDigest("confirm_execution_operation", c)
}

func recoverableExecutionOperationID(id string) bool {
	return nativeExecutionOperationID(id) || id == "workspace" || id == "prepare" || id == "gate" || id == "seal-submission" || id == "finalize" || id == "handoff-snapshot"
}

func nativeExecutionOperationID(id string) bool {
	return strings.HasPrefix(id, "process-") || strings.HasPrefix(id, "file-")
}

func confirmExecutionOperation(ctx context.Context, tx *sql.Tx, c ConfirmExecutionOperationCommand) error {
	original, state, err := readExecutionOperationConfirmationOrigin(ctx, tx, c)
	if err != nil {
		return err
	}
	if state == "settled" {
		if err = confirmSettledExecutionOperation(ctx, tx, c, original); err != nil {
			return err
		}
		return settleRetiredObservedExecution(ctx, tx, original)
	}
	if state != c.Operation.State {
		return ErrStaleRun
	}
	if state != "active" && state != "unknown" {
		return ErrInvalidResult
	}
	if err := validateExecutionOperationConfirmation(ctx, tx, c, original); err != nil {
		return err
	}
	if err := persistExecutionOperationConfirmation(ctx, tx, c); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id=?`, c.Project, c.RunID, c.Operation.ID)
	if err != nil {
		return err
	}
	return settleRetiredObservedExecution(ctx, tx, original)
}

func readExecutionOperationConfirmationOrigin(ctx context.Context, tx *sql.Tx, c ConfirmExecutionOperationCommand) (ExecutionRequest, string, error) {
	var raw []byte
	var key, state string
	var original ExecutionRequest
	if err := tx.QueryRowContext(ctx, `SELECT claim,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, c.Project, c.RunID, c.Operation.ID).Scan(&raw, &key, &state); err != nil {
		return original, state, err
	}
	if json.Unmarshal(raw, &original) != nil || key != c.Operation.Key || original.Project != c.Project || original.RunID != c.RunID {
		return original, state, ErrStaleRun
	}
	if c.Source != nil && (!reflect.DeepEqual(c.Source.Request, original) || c.Source.Operation.ID != c.Operation.ID || c.Source.Operation.Key != key) {
		return original, state, ErrStaleRun
	}
	return original, state, validateResourceCoverage(original.Resources, ExecutionResources{OperationKeys: []string{key}})
}

// Joining an effect can precede durable owner confirmation. The first receipt
// for an already-settled operation must still authenticate its exact source; it
// appends evidence without changing the settled state or the Run's result.
func confirmSettledExecutionOperation(ctx context.Context, tx *sql.Tx, c ConfirmExecutionOperationCommand, original ExecutionRequest) error {
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id=?`, c.Project, c.RunID, c.Operation.ID).Scan(&digest)
	if err == nil {
		if !equalDigest(digest, c.Receipt) {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if c.Source == nil {
		return ErrInvalidResult
	}
	if err := validateExecutionOperationConfirmation(ctx, tx, c, original); err != nil {
		return err
	}
	return persistExecutionOperationConfirmation(ctx, tx, c)
}

func persistExecutionOperationConfirmation(ctx context.Context, tx *sql.Tx, c ConfirmExecutionOperationCommand) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_confirmations VALUES(?,?,?,?,?)`, c.Project, c.RunID, c.Operation.ID, c.Receipt[:], canonicalJSON(c))
	return err
}

func validateExecutionOperationConfirmation(ctx context.Context, tx *sql.Tx, c ConfirmExecutionOperationCommand, original ExecutionRequest) error {
	if c.Source != nil {
		current, err := readExecutionOperationSource(ctx, tx, c.Project, c.RunID, c.Operation.ID)
		if err != nil {
			return err
		}
		if current.Operation != c.Operation || !reflect.DeepEqual(current, *c.Source) {
			return ErrStaleRun
		}
	} else if !nativeExecutionOperationID(c.Operation.ID) {
		return ErrInvalidResult
	}
	if c.NotStarted && !nativeExecutionOperationID(c.Operation.ID) && c.Source.RunState == "suspended" && c.Source.CurrentEpoch == original.Epoch && c.Source.CurrentClaimToken == original.ClaimToken {
		return nil
	}
	return validateExecutionOperationStart(ctx, tx, original, c.NotStarted)
}

func validateExecutionOperationStart(ctx context.Context, tx *sql.Tx, original ExecutionRequest, notStarted bool) error {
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
