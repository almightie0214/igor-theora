package flow

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"reflect"
)

// ReleaseExecutionOperationResourcesCommand carries exact trusted Studio cleanup
// evidence through Bridge. Cleanup proves local writer exit, not effect success.
type ReleaseExecutionOperationResourcesCommand struct {
	Request                     ExecutionRequest
	CommandID, OperationID, Key string
	Receipt                     [32]byte
}

// ExecutionOperationResourcesReleased authenticates retained cleanup evidence.
// It grants no execution authority and never ends a current recovery lifetime.
func (r Root) ExecutionOperationResourcesReleased(ctx context.Context, source ExecutionOperationSource, receipt [32]byte) (found bool, err error) {
	if r.store == nil {
		return false, ErrRuntimeUnavailable
	}
	if !nativeExecutionOperationID(source.Operation.ID) || receipt == ([32]byte{}) {
		return false, ErrInvalidResult
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		q := source.Request
		current, e := readExecutionOperationSource(ctx, tx, q.Project, q.RunID, source.Operation.ID)
		if e != nil {
			return e
		}
		if !bytes.Equal(current.OriginClaim, source.OriginClaim) || !reflect.DeepEqual(current.Request, q) || current.Operation.Key != source.Operation.Key {
			return ErrStaleRun
		}
		found, e = readExecutionOperationRelease(ctx, tx, q, source.Operation.ID, current.Operation.Key, current.OriginClaim, receipt)
		return e
	})
	return found, err
}

func readExecutionOperationRelease(ctx context.Context, tx *sql.Tx, q ExecutionRequest, id, key string, claim []byte, expected [32]byte) (bool, error) {
	var receipt, releasedClaim []byte
	var releasedKey string
	err := tx.QueryRowContext(ctx, `SELECT receipt_digest,claim,effect_key FROM flow_execution_operation_releases WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, id).Scan(&receipt, &releasedClaim, &releasedKey)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !equalDigest(receipt, expected) || !bytes.Equal(releasedClaim, claim) || releasedKey != key {
		return false, ErrIdempotencyConflict
	}
	return true, nil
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
	err := r.store.write(ctx, func(tx *sql.Tx) error {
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
	if err == nil {
		r.store.finishLiveOperation(c.Request.Project, c.Request.RunID, c.OperationID)
	}
	return err
}

func releaseExecutionOperationResources(ctx context.Context, tx *sql.Tx, c ReleaseExecutionOperationResourcesCommand) error {
	q := c.Request
	var claim []byte
	var key string
	if err := tx.QueryRowContext(ctx, `SELECT claim,effect_key FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, c.OperationID).Scan(&claim, &key); err != nil {
		return err
	}
	if key != c.Key || !matchesOperationClaim(claim, q) {
		return ErrStaleRun
	}
	if err := authenticateOperationOrigin(ctx, tx, q, claim); err != nil {
		return err
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	found, err := readExecutionOperationRelease(ctx, tx, q, c.OperationID, key, claim, c.Receipt)
	if err != nil || found {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_releases VALUES(?,?,?,?,?,?)`, q.Project, q.RunID, c.OperationID, key, claim, c.Receipt[:]); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='unknown' WHERE project=? AND run_id=? AND operation_id=? AND state='active'`, q.Project, q.RunID, c.OperationID)
	return err
}
