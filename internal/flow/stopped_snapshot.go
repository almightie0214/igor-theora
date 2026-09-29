package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

// StoppedSnapshotCommand is trusted Studio/Bridge composition after joining all
// local writers. It grants only preservation under the retained Stop, never
// model, Tool, process, publication, or workflow-completion authority.
type StoppedSnapshotCommand struct {
	Request               ExecutionRequest
	CommandID             string
	StopTarget            ExecutionTarget
	StopGeneration        uint64
	Path, Repository      string
	StoppedWriterEvidence string
}

type StoppedSnapshotPermit struct {
	Command   StoppedSnapshotCommand
	Operation ExecutionOperation
}

// ReadStoppedSnapshotPermit returns the original reservation for read-only
// reconciliation. It does not grant another Git effect under a cleared Stop.
func (r Root) ReadStoppedSnapshotPermit(ctx context.Context, project ProjectKey, run, operation string) (out StoppedSnapshotPermit, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	command, ok := strings.CutPrefix(operation, "snapshot-")
	if !ok || command == "" {
		return out, ErrInvalidResult
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	var raw []byte
	err = conn.QueryRowContext(ctx, `SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, project, command).Scan(&raw)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil || out.Command.Request.RunID != run || out.Command.Request.Project != project || out.Operation.ID != operation {
		return StoppedSnapshotPermit{}, ErrInvalidResult
	}
	return out, nil
}

func (r Root) ReserveStoppedSnapshot(ctx context.Context, c StoppedSnapshotCommand) (out StoppedSnapshotPermit, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Request.Project, c.CommandID); err != nil {
		return out, err
	}
	if !validExecutionTargetID(c.StoppedWriterEvidence) || c.StopGeneration == 0 {
		return out, ErrInvalidResult
	}
	wanted, err := normalizeResourceScope(ExecutionResources{WritePaths: []string{c.Path}, OperationKeys: []string{c.Repository}})
	if err != nil {
		return out, err
	}
	digest := commandDigest("stopped_snapshot", c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Request.Project, c.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if err = validateStoppedSnapshotSource(ctx, tx, c, wanted); err != nil {
			return err
		}
		if found {
			return nil
		}
		available, err := executionOperationAvailable(ctx, tx, c.Request, c.Repository)
		if err != nil || !available {
			return errors.Join(ErrOperationProtected, err)
		}
		out = StoppedSnapshotPermit{Command: c, Operation: ExecutionOperation{ID: "snapshot-" + c.CommandID, Key: c.Repository, State: "active"}}
		q := c.Request
		if _, err = tx.ExecContext(ctx, `INSERT INTO flow_execution_operations VALUES(?,?,?,?,?,'active')`, q.Project, q.RunID, out.Operation.ID, c.Repository, canonicalJSON(q)); err != nil {
			return err
		}
		return persistCommand(ctx, tx, q.Project, c.CommandID, out.Operation.ID, q.RunID, digest, out)
	})
	return out, err
}

func validateStoppedSnapshotSource(ctx context.Context, tx *sql.Tx, c StoppedSnapshotCommand, wanted ExecutionResources) error {
	q := c.Request
	if c.StopTarget.Project != q.Project || !targetIncludes(c.StopTarget, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
		return ErrStaleRun
	}
	hold, err := loadExecutionHold(ctx, tx, c.StopTarget)
	if err != nil {
		return err
	}
	if !hold.Active || hold.Generation != c.StopGeneration {
		return ErrExecutionStartStale
	}
	var stopped bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_stopped_dispatches d JOIN flow_claims c ON c.project=d.project AND c.run_id=d.run_id AND c.epoch=d.epoch AND c.claim_token=d.claim_token WHERE d.project=? AND d.run_id=? AND d.epoch=? AND d.claim_token=?)`, q.Project, q.RunID, q.Epoch, q.ClaimToken).Scan(&stopped)
	if err != nil || !stopped {
		return errors.Join(ErrStaleRun, err)
	}
	if err = authenticateOperationOrigin(ctx, tx, q, canonicalJSON(q)); err != nil {
		return err
	}
	if err = validateGateStoppedResources(ctx, tx, q, q.Resources); err != nil {
		return err
	}
	return validateResourceCoverage(q.Resources, wanted)
}

// Each Git command rechecks the original hold and exact retained reservation.
// A later Start or a resource release immediately invalidates the permit.
func (r Root) ValidateStoppedSnapshot(ctx context.Context, permit StoppedSnapshotPermit) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	c := permit.Command
	wanted, err := normalizeResourceScope(ExecutionResources{WritePaths: []string{c.Path}, OperationKeys: []string{c.Repository}})
	if err != nil {
		return err
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := validateStoppedSnapshotSource(ctx, tx, c, wanted); err != nil {
			return err
		}
		var recorded StoppedSnapshotPermit
		found, err := loadCommandReceipt(ctx, tx, c.Request.Project, c.CommandID, commandDigest("stopped_snapshot", c), &recorded)
		if err != nil || !found || !reflect.DeepEqual(recorded, permit) {
			return errors.Join(ErrStaleRun, err)
		}
		var state string
		if err = tx.QueryRowContext(ctx, `SELECT state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, c.Request.Project, c.Request.RunID, permit.Operation.ID).Scan(&state); err != nil {
			return err
		}
		if state != "active" && state != "unknown" {
			return ErrOperationReplayed
		}
		return nil
	})
}

// Completion settles only the preservation operation. A lost/unproven result
// remains unknown and retains resources; it cannot advance completion progress.
func (r Root) SettleStoppedSnapshot(ctx context.Context, permit StoppedSnapshotPermit, preservation [32]byte) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	c := permit.Command
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var recorded StoppedSnapshotPermit
		found, err := loadCommandReceipt(ctx, tx, c.Request.Project, c.CommandID, commandDigest("stopped_snapshot", c), &recorded)
		if err != nil || !found || !reflect.DeepEqual(recorded, permit) {
			return errors.Join(ErrStaleRun, err)
		}
		state := "unknown"
		if preservation != [32]byte{} {
			state = "settled"
			var recorded [32]byte
			found, err = loadCommandReceipt(ctx, tx, c.Request.Project, c.CommandID+"-preserved", commandDigest("snapshot_preserved", preservation), &recorded)
			if err != nil || found {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state=? WHERE project=? AND run_id=? AND operation_id=? AND state IN ('active','unknown')`, state, c.Request.Project, c.Request.RunID, permit.Operation.ID)
		if err != nil || preservation == [32]byte{} {
			return err
		}
		return persistCommand(ctx, tx, c.Request.Project, c.CommandID+"-preserved", permit.Operation.ID, c.Request.RunID, commandDigest("snapshot_preserved", preservation), preservation)
	})
}
