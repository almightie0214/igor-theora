package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (s *Store) QueryPreservedSourceAccountingLink(ctx context.Context, source, command string) (out PreservedSourceAccountingReceipt, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_preserved_source_links WHERE source=? AND command=?`, source, command).Scan(&raw); e != nil {
			return e
		}
		return json.Unmarshal(raw, &out)
	})
	return out, err
}

func (s *Store) QueryPreservedSourceObservation(ctx context.Context, source, command string) (request PreservedSourceCommand, out PreservedSourceSeal, found bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var input, output []byte
		e := tx.QueryRowContext(ctx, `SELECT request,observation FROM studio_preserved_source_observations WHERE source=? AND command=?`, source, command).Scan(&input, &output)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if e = json.Unmarshal(input, &request); e != nil {
			return e
		}
		if e = json.Unmarshal(output, &out); e != nil {
			return e
		}
		found = true
		return nil
	})
	return request, out, found, err
}

// QueryLatestPreservedSourceObservation returns only an owner-authenticated
// reconciliation observation; the immutable initial seal remains separate.
func (s *Store) QueryLatestPreservedSourceObservation(ctx context.Context, source string) (request PreservedSourceCommand, out PreservedSourceSeal, found bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var input, output []byte
		e := tx.QueryRowContext(ctx, `SELECT request,observation FROM studio_preserved_source_observations WHERE source=? ORDER BY rowid DESC LIMIT 1`, source).Scan(&input, &output)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if e = json.Unmarshal(input, &request); e != nil {
			return e
		}
		if e = json.Unmarshal(output, &out); e != nil {
			return e
		}
		found = true
		return nil
	})
	return request, out, found, err
}
