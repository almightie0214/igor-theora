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
		if _, err := tx.ExecContext(ctx, `UPDATE flow_runs SET checkpoint=? WHERE project=? AND id=? AND epoch=? AND claim_token=? AND state='running'`, receipt, q.Project, q.RunID, q.Epoch, q.ClaimToken); err != nil {
			return err
		}
		return persistCommand(ctx, tx, q.Project, id, q.RunID, q.RunID, digest, receipt)
	})
}
