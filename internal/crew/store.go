package crew

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"sync"

	"github.com/almightie0214/igor-theora/internal/schemacheck"
)

//go:embed schema.sql
var schemaSQL string

var currentSchema = schemacheck.New(schemaSQL + temporaryToolSchema)

// Store borrows Bridge's DB and never closes it. The caller owns database lifetime
// and exclusive directory ownership. SQL and schema remain Crew-owned.
type Store struct {
	db        *sql.DB
	metadata  map[chan struct{}]struct{}
	writer    sync.Mutex
	temporary sync.Mutex
	closed    bool
}

func OpenStore(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("Crew requires a database")
	}
	s := &Store{db: db}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var initialized int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='crew_revisions' COLLATE NOCASE").Scan(&initialized); err != nil {
			return err
		}
		if initialized == 0 {
			var partial int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE lower(name) GLOB 'crew_*'").Scan(&partial); err != nil {
				return err
			}
			if partial != 0 {
				return ErrInvalidSchema
			}
			if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, temporaryToolSchema); err != nil {
			return err
		}
		return checkSchema(ctx, tx)
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func checkSchema(ctx context.Context, tx *sql.Tx) error {
	if err := currentSchema.Verify(ctx, tx); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSchema, err)
	}
	return nil
}

// transaction serializes local access before snapshot acquisition. Every checked
// out connection enables foreign keys; a pooled db.Exec would not ensure this.
func (s *Store) transaction(ctx context.Context, apply func(*sql.Tx) error) (err error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return ErrRuntimeUnavailable
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return err
	}
	var enabled int
	if err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 1 {
		return errors.New("Crew foreign keys unavailable")
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if e := tx.Rollback(); e != nil && !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	before := s.metadataWriteCount(ctx, tx)
	if err = apply(tx); err != nil {
		return err
	}
	changes := s.metadataChanged(ctx, tx, before)
	if err := tx.Commit(); err != nil {
		return err
	}
	s.publishMetadataChanges(changes)
	return nil
}
