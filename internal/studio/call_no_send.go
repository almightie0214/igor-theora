package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Only a trusted domain adapter before transport may call this writer. The
// transaction and schema exclude an intent, including a concurrent admission.
func saveCallNoSendTx(ctx context.Context, tx *sql.Tx, operation CallOperation) error {
	var stored []byte
	if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_call_operations WHERE selection=?`, operation.OperationID).Scan(&stored); err != nil {
		return err
	}
	var reserved CallOperation
	if json.Unmarshal(stored, &reserved) != nil || reserved != operation {
		return ErrConflict
	}
	raw, err := json.Marshal(operation)
	if err != nil {
		return err
	}
	var previous []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_http_responses WHERE call_id=? AND kind='pre_intent_no_send'`, operation.OperationID).Scan(&previous)
	if err == nil {
		if !bytes.Equal(previous, raw) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_http_responses VALUES(?,?,?,0,?,?,?)`, operation.OperationID, operation.Binding.Dispatch, "pre_intent_no_send", "pre_intent_no_send", raw, responseDigest(raw))
	return err
}

func (s *Store) closeUnsentAuthoring(ctx context.Context, selected SelectionReceipt) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		return saveCallNoSendTx(ctx, tx, CallOperation{OperationID: selected.ID, Binding: selected.Binding})
	})
}
