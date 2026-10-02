package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// The response is the durable retry source. Never accept replacement quota from
// a replay caller and never perform network I/O while projecting it.
func (s *Store) projectDispatchQuota(ctx context.Context, dispatch string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT evidence FROM studio_http_responses WHERE dispatch=? AND record_id='response'`, dispatch).Scan(&raw); err != nil {
			return err
		}
		var out DispatchEvidence
		if err := json.Unmarshal(raw, &out); err != nil {
			return err
		}
		if out.OAuth == nil || out.OAuth.Quota == nil {
			return nil
		}
		q := out.OAuth.Quota
		if q.Revision != "dispatch-quota-"+dispatch || q.Binding == nil || q.Binding.Grant != out.OAuth.Grant {
			return ErrConflict
		}
		return s.insertResponseQuotaTx(ctx, tx, *q)
	})
}

func (s *Store) insertResponseQuotaTx(ctx context.Context, tx *sql.Tx, q QuotaObservation) error {
	if q.Source != codexResponseQuotaSource || q.Binding == nil || q.Scope.Principal != q.Binding.Grant.PrincipalRef {
		return ErrConflict
	}
	if err := validateObservationBinding(ctx, tx, q.Binding); err != nil {
		return err
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	var old []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='quota' AND revision=?`, q.Revision).Scan(&old)
	if err == nil {
		if !bytes.Equal(raw, old) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_observations(kind,revision,evidence) VALUES('quota',?,?)`, q.Revision, raw)
	if err == nil {
		s.metadataPending |= MetadataAccounts
	}
	return err
}

// Both recovery and rendering require the current exact account binding, not a
// shared quota group or principal alias. Stale responses remain canonical only.
const accountQuotaPredicate = `json_extract(q.evidence,'$.Binding.Grant.Account')=?
 AND json_extract(q.evidence,'$.Binding.Grant.PrincipalRef')=?
 AND json_extract(q.evidence,'$.Binding.Grant.AuthGeneration')=?
 AND json_extract(q.evidence,'$.Binding.Grant.CredentialRevision')=?
 AND json_extract(q.evidence,'$.Binding.ConfigurationRevision')=?`

func accountQuotaArgs(a AccountSnapshot) []any {
	return []any{a.ID, a.PrincipalRef, a.AuthGeneration, a.CredentialRevision, a.ConfigurationRevision}
}

// Query-time repair covers a crash after response commit but before projection.
// It runs only local persistence; failure leaves cached observations untouched.
func (s *Store) replayAccountQuotasTx(ctx context.Context, tx *sql.Tx, a AccountSnapshot) error {
	rows, err := tx.QueryContext(ctx, `WITH q AS (
 SELECT json_extract(CAST(evidence AS TEXT),'$.OAuth.Quota') AS evidence FROM studio_http_responses
 WHERE record_id='response' AND json_type(CAST(evidence AS TEXT),'$.OAuth.Quota')='object')
 SELECT q.evidence FROM q WHERE `+accountQuotaPredicate+`
 AND NOT EXISTS(SELECT 1 FROM studio_observations o WHERE o.kind='quota' AND o.revision=json_extract(q.evidence,'$.Revision'))`, accountQuotaArgs(a)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var pending []QuotaObservation
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return err
		}
		var q QuotaObservation
		if err = json.Unmarshal(raw, &q); err != nil {
			return err
		}
		pending = append(pending, q)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, q := range pending {
		if err = s.insertResponseQuotaTx(ctx, tx, q); err != nil {
			return err
		}
	}
	return nil
}
