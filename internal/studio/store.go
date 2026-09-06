package studio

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

//go:embed manifest_schema.sql
var manifestSchemaSQL string

//go:embed accounts_schema.sql
var accountsSchemaSQL string

//go:embed rotation_schema.sql
var rotationSchemaSQL string

//go:embed dispatch_schema.sql
var dispatchSchemaSQL string

//go:embed tools_schema.sql
var toolsSchemaSQL string

//go:embed process_schema.sql
var processSchemaSQL string

//go:embed continuation_schema.sql
var continuationSchemaSQL string

var ErrUnavailable = errors.New("Studio storage unavailable")
var ErrConflict = errors.New("Studio command identity conflict")

// Store borrows the Bridge database. Its caller owns DB lifetime and authenticates
// project/agent scope; handles are scoped identifiers, not bearer credentials.
// No raw journal or cross-agent query surface is exposed.
type Store struct {
	codexNetwork
	db        *sql.DB
	writer    sync.Mutex
	closed    bool
	refreshMu sync.Mutex
	refreshes map[AccountID]*refreshFlight
}

const JournalSchemaVersion = 2

func OpenStore(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, ErrUnavailable
	}
	s := &Store{db: db}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS studio_schema(singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, accountsSchemaSQL+rotationSchemaSQL+dispatchSchemaSQL+toolsSchemaSQL+processSchemaSQL+continuationSchemaSQL+loopSchemaSQL+progressSchemaSQL+budgetSchemaSQL+observationSchemaSQL); err != nil {
			return err
		}
		var version int
		err := tx.QueryRowContext(ctx, `SELECT version FROM studio_schema WHERE singleton=1`).Scan(&version)
		if err == nil {
			if version == 1 {
				if _, err = tx.ExecContext(ctx, manifestSchemaSQL); err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, `UPDATE studio_schema SET version=? WHERE singleton=1`, JournalSchemaVersion)
				return err
			}
			if version != JournalSchemaVersion {
				return fmt.Errorf("unsupported Studio schema: %d", version)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.ExecContext(ctx, schemaSQL+manifestSchemaSQL); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_schema VALUES(1,?)`, JournalSchemaVersion)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) transaction(ctx context.Context, apply func(*sql.Tx) error) (err error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return ErrUnavailable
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
		return errors.New("Studio foreign keys unavailable")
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

// Shutdown drains admitted access without closing the borrowed database.
func (s *Store) Shutdown() {
	s.writer.Lock()
	defer s.writer.Unlock()
	s.closed = true
}
