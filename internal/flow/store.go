package flow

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

//go:embed execution_resource_schema.sql
var executionResourceSchemaSQL string

//go:embed integration_schema.sql
var integrationSchemaSQL string

//go:embed execution_scope_schema.sql
var executionScopeSchemaSQL string

//go:embed execution_control_schema.sql
var executionControlSchemaSQL string

//go:embed scoped_execution_control_schema.sql
var scopedExecutionControlSchemaSQL string

var errInvalidSchema = errors.New("invalid Flow storage schema")

var currentSchemaWithoutWorkAgents = schemacheck.New(schemaSQL + executionResourceSchemaSQL + integrationSchemaSQL + executionScopeSchemaSQL + executionControlSchemaSQL + scopedExecutionControlSchemaSQL + tokenAllocationSchema + prerequisiteSchema + investigationSchema + knowledgeSchema + currentExecutionSchema + workflowSchema + preservedSourceSchema)
var currentSchema = schemacheck.New(schemaSQL + executionResourceSchemaSQL + integrationSchemaSQL + executionScopeSchemaSQL + executionControlSchemaSQL + scopedExecutionControlSchemaSQL + tokenAllocationSchema + workAgentSchema + prerequisiteSchema + investigationSchema + knowledgeSchema + currentExecutionSchema + workflowSchema + preservedSourceSchema)

// store borrows Bridge's DB; it never closes it. All Flow access checks out a
// configured connection, including reads. Configuring db.Exec once is unsafe:
// database/sql may select a different physical connection for the next call.
type store struct {
	db        *sql.DB
	metadata  map[chan struct{}]struct{}
	writer    sync.Mutex
	admission sync.Mutex
	stopMu    sync.Mutex
	stopID    uint64
	stopEvent map[uint64]func(ExecutionStopEvent)
	runtime   runtimeState
	closed    bool // guarded by writer; shutdown rejects even receipt replays
}

func newStore(ctx context.Context, db *sql.DB) (*store, error) {
	if db == nil {
		return nil, errors.New("Flow requires a database")
	}
	s := &store{db: db}
	if err := WithStorageTransaction(ctx, db, func(tx *sql.Tx) error {
		if err := TransitionExecutionStorage(ctx, tx); err != nil {
			return err
		}
		if err := initializeSchema(ctx, tx); err != nil {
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
		if _, err := tx.Exec(executionControlSchemaSQL + scopedExecutionControlSchemaSQL + tokenAllocationSchema + workAgentSchema + prerequisiteSchema + investigationSchema + knowledgeSchema + currentExecutionSchema + workflowSchema + preservedSourceSchema); err != nil {
			return err
		}
		if err := currentSchema.Verify(ctx, tx); err != nil {
			return fmt.Errorf("%w: %v", errInvalidSchema, err)
		}
		return nil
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
func (s *store) write(ctx context.Context, apply func(*sql.Tx) error) error {
	return s.commit(ctx, apply, true)
}

func (s *store) commit(ctx context.Context, apply func(*sql.Tx) error, metadata bool) (err error) {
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
	before := s.metadataWriteCount(ctx, tx)
	if err := apply(tx); err != nil {
		return fmt.Errorf("Flow transaction: %w", err)
	}
	changes := s.metadataChanged(ctx, tx, before)
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("Flow commit: %w", err)
	}
	s.publishMetadataChanges(metadata && changes)
	return nil
}

func initializeSchema(ctx context.Context, tx *sql.Tx) error {
	var initialized int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='flow_goals' COLLATE NOCASE").Scan(&initialized); err != nil {
		return err
	}
	if initialized != 0 {
		return nil
	}
	var partial int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE lower(name) GLOB 'flow_*'").Scan(&partial); err != nil {
		return err
	}
	if partial != 0 {
		return errInvalidSchema
	}
	_, err := tx.ExecContext(ctx, schemaSQL)
	return err
}
