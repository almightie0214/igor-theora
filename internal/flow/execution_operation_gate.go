package flow

import (
	"bytes"
	"context"
	"database/sql"
)

// The existing Gate owner confirmation is the only authority to reconcile an
// interrupted Gate operation. Unrelated held effects are never inferred ended
// from a Gate process receipt. The update and slot release share its transaction.
func confirmGateExecutionOperation(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	rows, err := tx.QueryContext(ctx, `SELECT operation_id,claim FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, q.Project, q.RunID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			break
		}
		if id != "gate" || !bytes.Equal(raw, canonicalJSON(q)) {
			err = ErrIntegrationReconciliationRequired
			break
		}
	}
	readErr := rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id='gate' AND state!='settled'`, q.Project, q.RunID)
	return err
}
