package flow

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
)

// ReleaseExecutionOperationResourcesCommand carries exact trusted Studio cleanup
// evidence through Bridge. Cleanup proves local writer exit, not effect success.
type ReleaseExecutionOperationResourcesCommand struct {
	Request                     ExecutionRequest
	CommandID, OperationID, Key string
	Receipt                     [32]byte
}

// ReleaseExecutionOperationResources accepts late evidence from the original
// execution across claim rotation, without granting that executor new authority.
func (r Root) ReleaseExecutionOperationResources(ctx context.Context, c ReleaseExecutionOperationResourcesCommand) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Request.Project, c.CommandID); err != nil {
		return err
	}
	if !nativeExecutionOperationID(c.OperationID) || c.Receipt == ([32]byte{}) {
		return ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("release_execution_operation_resources", c)
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var receipt ReleaseExecutionOperationResourcesCommand
		found, err := loadCommandReceipt(ctx, tx, c.Request.Project, c.CommandID, digest, &receipt)
		if err != nil || found {
			return err
		}
		if err := releaseExecutionOperationResources(ctx, tx, c); err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Request.Project, c.CommandID, c.Request.RunID, c.Request.RunID, digest, c)
	})
}

func releaseExecutionOperationResources(ctx context.Context, tx *sql.Tx, c ReleaseExecutionOperationResourcesCommand) error {
	q := c.Request
	var claim []byte
	var key string
	if err := tx.QueryRowContext(ctx, `SELECT claim,effect_key FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, c.OperationID).Scan(&claim, &key); err != nil {
		return err
	}
	if key != c.Key || !bytes.Equal(claim, canonicalJSON(q)) {
		return ErrStaleRun
	}
	if err := authenticateOperationOrigin(ctx, tx, q, claim); err != nil {
		return err
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	var receipt, releasedClaim []byte
	var releasedKey string
	err := tx.QueryRowContext(ctx, `SELECT receipt_digest,claim,effect_key FROM flow_execution_operation_releases WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, c.OperationID).Scan(&receipt, &releasedClaim, &releasedKey)
	if err == nil {
		if !equalDigest(receipt, c.Receipt) || !bytes.Equal(releasedClaim, claim) || releasedKey != key {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_releases VALUES(?,?,?,?,?,?)`, q.Project, q.RunID, c.OperationID, key, claim, c.Receipt[:]); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='unknown' WHERE project=? AND run_id=? AND operation_id=? AND state='active'`, q.Project, q.RunID, c.OperationID)
	return err
}

// A release removes the local writer hold only. Every history/effect query must
// continue to observe the original nonsettled operation.
const executionOperationLocalHold = `o.state!='settled' AND NOT EXISTS(
 SELECT 1 FROM flow_execution_operation_releases released
 WHERE released.project=o.project AND released.run_id=o.run_id AND released.operation_id=o.operation_id)`
