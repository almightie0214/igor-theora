package crew

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"sync"
)

//go:embed schema.sql
var schemaSQL string

// Store borrows Bridge's DB and never closes it. The caller owns database lifetime
// and exclusive directory ownership. SQL and schema remain Crew-owned.
type Store struct {
	db     *sql.DB
	writer sync.Mutex
	closed bool
}

func OpenStore(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("Crew requires a database")
	}
	s := &Store{db: db}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS crew_schema (singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL CHECK(version>0))`); err != nil {
			return err
		}
		err := checkSchema(ctx, tx)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO crew_schema VALUES(1,?)", ConfigSchemaVersion)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func checkSchema(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "SELECT version FROM crew_schema WHERE singleton=1").Scan(&version); err != nil {
		return err
	}
	if version != ConfigSchemaVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedSchema, version)
	}
	rows, err := tx.QueryContext(ctx, "SELECT project,account FROM crew_account_connections LIMIT 0")
	if err != nil {
		return fmt.Errorf("%w: account connections unavailable", ErrUnsupportedSchema)
	}
	return rows.Close()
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
	if err = apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}
