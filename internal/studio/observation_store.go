package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const observationSchemaSQL = `
CREATE TABLE IF NOT EXISTS studio_observations (
 kind TEXT NOT NULL,
 revision TEXT NOT NULL,
 evidence BLOB NOT NULL,
 PRIMARY KEY(kind, revision)
);
CREATE TRIGGER IF NOT EXISTS studio_observations_no_update
BEFORE UPDATE ON studio_observations BEGIN SELECT RAISE(ABORT, 'immutable observation'); END;
CREATE TRIGGER IF NOT EXISTS studio_observations_no_delete
BEFORE DELETE ON studio_observations BEGIN SELECT RAISE(ABORT, 'immutable observation'); END;
`

func (s *Store) recordObservation(ctx context.Context, kind, revision string, evidence any) error {
	raw, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	if len(raw) > 1024*1024 {
		return ErrConflict
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var old []byte
		err := tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind=? AND revision=?`, kind, revision).Scan(&old)
		if err == nil {
			if !bytes.Equal(old, raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_observations VALUES(?,?,?)`, kind, revision, raw)
		if err == nil {
			s.metadataPending |= MetadataAccounts
		}
		return err
	})
}

func (s *Store) readObservation(ctx context.Context, kind, revision string, out any) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind=? AND revision=?`, kind, revision).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnavailable
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, out)
	})
}
