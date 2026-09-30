package flow

import (
	"context"
	"database/sql"
	"errors"
)

// PrepareIntegrationRetry restores the original publication operation under
// current authority when the intent commit preceded its operation reservation.
// It also protects a joined operation whose target now needs reconciliation.
func (r Root) PrepareIntegrationRetry(ctx context.Context, intent IntegrationIntent) (out ExecutionOperationSource, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := validateRetainedIntegrationIntent(ctx, tx, intent); err != nil {
			return err
		}
		var err error
		out, err = readExecutionOperationSource(ctx, tx, intent.Request.Project, intent.Request.RunID, "publish")
		missing := errors.Is(err, sql.ErrNoRows)
		if missing {
			out, err = absentPublicationOperation(ctx, tx, intent.Request)
		}
		if err != nil {
			return err
		}
		// The operation's process can be joined while its target effect is still
		// unknown. Reconciliation must reserve it before a fresh CAS or conflict.
		out.Operation.State = "unknown"
		if err = r.store.validateIntegrationRetrySource(ctx, tx, intent, out); err != nil {
			return err
		}
		if missing {
			_, err = tx.ExecContext(ctx, `INSERT INTO flow_execution_operations VALUES(?,?,?,?,?,'unknown')`, intent.Request.Project, intent.Request.RunID, "publish", out.Operation.Key, canonicalJSON(intent.Request))
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='unknown' WHERE project=? AND run_id=? AND operation_id='publish'`, intent.Request.Project, intent.Request.RunID)
		}
		return err
	})
	return out, err
}

func absentPublicationOperation(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (out ExecutionOperationSource, err error) {
	if len(q.Resources.OperationKeys) != 1 {
		return out, ErrInvalidResult
	}
	if err = authenticateOperationOrigin(ctx, tx, q, canonicalJSON(q)); err != nil {
		return out, err
	}
	out.Request, out.Stage = q, DevelopmentPublish
	out.Operation = ExecutionOperation{ID: "publish", Key: q.Resources.OperationKeys[0], State: "unknown"}
	err = tx.QueryRowContext(ctx, `SELECT state,epoch,claim_token,(SELECT max(epoch) FROM flow_epochs) FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&out.RunState, &out.CurrentEpoch, &out.CurrentClaimToken, &out.RuntimeEpoch)
	return out, err
}
