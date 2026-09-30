package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
)

// RecordExecutionCheckpoint associates Studio's opaque receipt with the current
// Flow execution. It does not infer completion or grant another executor lease.
func (r Root) RecordExecutionCheckpoint(ctx context.Context, q ExecutionRequest, receipt []byte) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if len(receipt) == 0 || len(receipt) > 65536 {
		return ErrStaleRun
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := sha256.Sum256(receipt)
	id := fmt.Sprintf("execution-checkpoint/%s/%x", q.RunID, digest)
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		var previous []byte
		found, err := loadCommandReceipt(ctx, tx, q.Project, id, digest, &previous)
		if err != nil || found {
			return err
		}
		if err := persistExecutionCheckpoint(ctx, tx, q.Project, q.RunID, receipt); err != nil {
			return err
		}
		return persistCommand(ctx, tx, q.Project, id, q.RunID, q.RunID, digest, receipt)
	})
}

// A live Studio checkpoint can precede any result observation. Keep its native
// bytes immutable and move only the head; acceptance reuses this exact record.
func persistExecutionCheckpoint(ctx context.Context, tx *sql.Tx, project ProjectKey, execution string, receipt []byte) error {
	digest := sha256.Sum256(receipt)
	if _, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_checkpoints VALUES(?,?,?,?) ON CONFLICT(project,execution_id,digest) DO NOTHING`, project, execution, digest[:], receipt); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_checkpoint_heads VALUES(?,?,?) ON CONFLICT(project,execution_id) DO UPDATE SET digest=excluded.digest`, project, execution, digest[:])
	return err
}
