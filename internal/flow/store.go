package flow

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

//go:embed call_schema.sql
var callSchemaSQL string

//go:embed execution_resource_schema.sql
var executionResourceSchemaSQL string

//go:embed integration_schema.sql
var integrationSchemaSQL string

//go:embed execution_scope_schema.sql
var executionScopeSchemaSQL string

//go:embed execution_policy_schema.sql
var executionPolicySchemaSQL string

//go:embed execution_control_schema.sql
var executionControlSchemaSQL string

const schemaVersion = 1

var errUnsupportedSchema = errors.New("unsupported Flow schema")

// store borrows Bridge's DB; it never closes it. All Flow access checks out a
// configured connection, including reads. Configuring db.Exec once is unsafe:
// database/sql may select a different physical connection for the next call.
type store struct {
	db        *sql.DB
	writer    sync.Mutex
	admission sync.Mutex
	runtime   runtimeState
	closed    bool // guarded by writer; shutdown rejects even receipt replays
}

func newStore(ctx context.Context, db *sql.DB) (*store, error) {
	if db == nil {
		return nil, errors.New("Flow requires a database")
	}
	s := &store{db: db}
	if err := s.write(ctx, func(tx *sql.Tx) error {
		if err := initializeSchema(tx); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT project,run_id,agent_run,request,state FROM flow_run_call_waits LIMIT 0`)
		if err != nil {
			return fmt.Errorf("%w: call wait storage requires operator action", errUnsupportedSchema)
		}
		if err := rows.Close(); err != nil {
			return err
		}

		if _, err := tx.Exec(callSchemaSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(executionResourceSchemaSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(integrationSchemaSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(executionScopeSchemaSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(executionPolicySchemaSQL); err != nil {
			return err
		}
		_, err = tx.Exec(executionControlSchemaSQL)
		return err
	}); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *store) connection(ctx context.Context) (*sql.Conn, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("Flow connection: %w", err)
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err == nil {
		var enabled int
		err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled)
		if err == nil && enabled != 1 {
			err = errors.New("foreign keys unavailable")
		}
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("Flow connection invariant: %w", err), conn.Close())
	}
	return conn, nil
}

// write is the single commit boundary for projections, audit, receipts and
// ownership. The callback does only database work, never executor calls or waits.
// A commit error is infrastructure failure, not semantic failure or a receipt;
// callers resolve ambiguous commits by retrying the same command identity.
func (s *store) write(ctx context.Context, apply func(*sql.Tx) error) (err error) {
	// One live runtime owns this DB under Bridge's exclusive directory lock.
	// Serialize local writers before their read snapshots to avoid SQLite upgrades.
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("Flow begin: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err := apply(tx); err != nil {
		return fmt.Errorf("Flow transaction: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("Flow commit: %w", err)
	}
	return nil
}

func initializeSchema(tx *sql.Tx) error {
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS flow_schema (singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL CHECK(version>0))"); err != nil {
		return err
	}
	var version int
	err := tx.QueryRow("SELECT version FROM flow_schema WHERE singleton=1").Scan(&version)
	if err == nil {
		if version != schemaVersion {
			return fmt.Errorf("%w: %d (supported %d)", errUnsupportedSchema, version, schemaVersion)
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(schemaSQL); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO flow_schema(singleton,version) VALUES(1,?)", schemaVersion)
	return err
}
