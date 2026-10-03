package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
)

func (s *Store) callOwner(ctx context.Context, id string) (out CallOwner, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT owner FROM studio_selections WHERE id=?`, id).Scan(&raw)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, out.validate()
}

// Usage is validated with the original immutable call before either domain's
// projections are written. Current claim or draft head is not a settlement gate.
func validateCallResponseTx(ctx context.Context, tx *sql.Tx, out DispatchEvidence) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT evidence FROM studio_http_intents WHERE dispatch=? AND selection=?`, out.Dispatch, out.Operation.OperationID).Scan(&raw); err != nil {
		return err
	}
	var intent DispatchEvidence
	if err := json.Unmarshal(raw, &intent); err != nil {
		return err
	}
	if intent.Operation != out.Operation || intent.RequestDigest != out.RequestDigest {
		return ErrConflict
	}
	if (intent.Invocation == nil) != (out.Invocation == nil) {
		return ErrConflict
	}
	if out.Invocation == nil {
		return validateOriginalCallFacts(ctx, tx, out)
	}
	if !sameCallOperation(intent, out) {
		return ErrConflict
	}
	request, err := json.Marshal(out.Invocation.Request)
	if err != nil {
		return err
	}
	original, err := json.Marshal(intent.Invocation.Request)
	if err != nil {
		return err
	}
	if !bytes.Equal(request, original) || intent.Invocation.CommonDigest != out.Invocation.CommonDigest {
		return ErrConflict
	}
	if err := validateInvocationUsage(out.Invocation.Result.Usage); err != nil {
		return err
	}
	return validateOriginalCallFacts(ctx, tx, out)
}

// Domain admission is checked by the caller inside this same transaction. This
// writer owns the single selection/operation journal for both actual sources.
func saveCallSelectionTx(ctx context.Context, tx *sql.Tx, owner CallOwner, invocation, dispatch string, attempt uint32, request []byte, selected SelectionReceipt) error {
	if err := owner.validate(); err != nil {
		return err
	}
	source, err := json.Marshal(owner)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(selected)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO studio_selections VALUES(?,?,?,?,?,?,?,?,?,?)`, selected.ID, source, invocation, dispatch, selected.Policy.Provider, selected.Policy.Revision, selected.Cursor, request, raw, attempt); err != nil {
		return err
	}
	operation, err := json.Marshal(CallOperation{OperationID: selected.ID, Binding: selected.Binding})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_call_operations VALUES(?,?)`, selected.ID, operation)
	return err
}

func saveCallIntentTx(ctx context.Context, tx *sql.Tx, owner CallOwner, out DispatchEvidence) error {
	if err := owner.validate(); err != nil {
		return err
	}
	source, err := json.Marshal(owner)
	if err != nil {
		return err
	}
	var stored []byte
	if err := tx.QueryRowContext(ctx, `SELECT owner FROM studio_selections WHERE id=?`, out.Operation.OperationID).Scan(&stored); err != nil {
		return err
	}
	var reserved CallOwner
	if json.Unmarshal(stored, &reserved) != nil || reserved != owner {
		return ErrConflict
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_http_intents(dispatch,owner,selection,evidence) VALUES(?,?,?,?)`, out.Dispatch, source, out.Operation.OperationID, raw)
	return err
}

// Normal response and recovery records require the matching durable intent.
// The schema also enforces exclusion from trusted pre-intent no-send records.
func appendCallRecordTx(ctx context.Context, tx *sql.Tx, dispatch, id, kind string, raw []byte) error {
	var call string
	if err := tx.QueryRowContext(ctx, `SELECT selection FROM studio_http_intents WHERE dispatch=?`, dispatch).Scan(&call); err != nil {
		return err
	}
	sequence := int64(0)
	if kind != "response" {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM studio_http_responses WHERE dispatch=?`, dispatch).Scan(&sequence); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO studio_http_responses(call_id,dispatch,record_id,sequence,kind,evidence,digest) VALUES(?,?,?,?,?,?,?)`, call, dispatch, id, sequence, kind, raw, responseDigest(raw))
	return err
}
