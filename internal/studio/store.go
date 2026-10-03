// Package studio owns rooms, agent lanes, model invocation, tools, and workspaces.
// It does not decide Graph lifecycle or modify Crew authority.
package studio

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
	temporaryTools *TemporaryToolPort
	codexNetwork
	db              *sql.DB
	metadata        map[chan MetadataChange]struct{}
	metadataPending MetadataChange // transaction-local classification, under writer
	writer          sync.Mutex
	closed          bool
	subscriptions   map[*RunLogSubscription]struct{}
	subscriptionWG  sync.WaitGroup
	refreshMu       sync.Mutex
	refreshes       map[AccountID]*refreshFlight
	availabilityMu  sync.Mutex
	availability    chan struct{}
}

//go:embed lane_messages_schema.sql
var laneMessagesSchemaSQL string

var currentSchema = schemacheck.New(schemaSQL + manifestSchemaSQL + accountsSchemaSQL + rotationSchemaSQL + dispatchSchemaSQL + toolsSchemaSQL + processSchemaSQL + continuationSchemaSQL + loopSchemaSQL + progressSchemaSQL + budgetSchemaSQL + observationSchemaSQL + laneMessagesSchemaSQL + tokenSupervisionSchema + processDelegationSchema + temporaryToolSchema + logTimeSchema + runLogObservationSchema + implementationFinalizationSchema + learningCandidateSchemaSQL + toolConsumptionSchema + activeWorkSchema + projectSourceSchemaSQL + retrievalObservationSchemaSQL + contextPagingSchemaSQL + currentExecutionSchema + sessionSchema + preservedSourceSchema + authoringSchema)

func OpenStore(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, ErrUnavailable
	}
	s := &Store{db: db, subscriptions: make(map[*RunLogSubscription]struct{})}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var initialized int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='studio_rooms' COLLATE NOCASE`).Scan(&initialized); err != nil {
			return err
		}
		if initialized != 0 {
			if err := validateWorkExecutionStorage(ctx, tx); err != nil {
				return err
			}
			if err := validateCredentialStorage(ctx, tx); err != nil {
				return err
			}
			if err := initializeLaneMessageStorage(ctx, tx); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, tokenSupervisionSchema+processDelegationSchema+temporaryToolSchema+logTimeSchema+runLogObservationSchema+implementationFinalizationSchema+learningCandidateSchemaSQL+toolConsumptionSchema+activeWorkSchema+projectSourceSchemaSQL+retrievalObservationSchemaSQL+contextPagingSchemaSQL+currentExecutionSchema+sessionSchema+preservedSourceSchema+authoringSchema); err != nil {
				return err
			}
			if err := validateRuntimeStorage(ctx, tx); err != nil {
				return err
			}
		} else {
			var partial int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE lower(name) GLOB 'studio_*'`).Scan(&partial); err != nil {
				return err
			}
			if partial != 0 {
				return ErrConflict
			}
			if _, err := tx.ExecContext(ctx, schemaSQL+manifestSchemaSQL+accountsSchemaSQL+rotationSchemaSQL+dispatchSchemaSQL+toolsSchemaSQL+processSchemaSQL+continuationSchemaSQL+loopSchemaSQL+progressSchemaSQL+budgetSchemaSQL+observationSchemaSQL+laneMessagesSchemaSQL+tokenSupervisionSchema+processDelegationSchema+temporaryToolSchema+logTimeSchema+runLogObservationSchema+implementationFinalizationSchema+learningCandidateSchemaSQL+toolConsumptionSchema+activeWorkSchema+projectSourceSchemaSQL+retrievalObservationSchemaSQL+contextPagingSchemaSQL+currentExecutionSchema+sessionSchema+preservedSourceSchema+authoringSchema); err != nil {
				return err
			}
		}
		if err := currentSchema.Verify(ctx, tx); err != nil {
			return fmt.Errorf("%w: %v", ErrConflict, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// FTS is a derived accelerator. Missing module support or a corrupt optional
	// index degrades search; it must never make canonical Studio storage fail open.
	_, _ = db.ExecContext(ctx, projectSourceFTSSchema)
	return s, nil
}

// Reopening validates the current credential contract without DDL or backfill.
// Immutable metadata may outlive disposed payloads, but a live payload must have
// explicit OAuth provenance. No insert/delete compatibility trigger is allowed.
func validateCredentialStorage(ctx context.Context, tx *sql.Tx) error {
	var required, extra int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='trigger' AND lower(name) IN ('studio_credentials_no_update','studio_credential_metadata_no_update','studio_credential_metadata_no_delete')`).Scan(&required); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='trigger' AND lower(tbl_name)='studio_credentials' AND lower(name)<>'studio_credentials_no_update'`).Scan(&extra); err != nil {
		return err
	}
	if required != 3 || extra != 0 {
		return ErrConflict
	}
	var invalid int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM studio_credentials c LEFT JOIN studio_credential_metadata m ON m.revision=c.revision AND m.account=c.account WHERE m.revision IS NULL OR m.kind<>'oauth' OR m.principal='' OR m.generation<=0 LIMIT 1`).Scan(&invalid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		return ErrConflict
	}
	return err
}

type transactionBoundaryError struct{ cause error }

func (e *transactionBoundaryError) Error() string { return e.cause.Error() }
func (e *transactionBoundaryError) Unwrap() error { return e.cause }

func transactionBoundary(err error) error {
	if err == nil {
		return nil
	}
	return &transactionBoundaryError{cause: err}
}

func (s *Store) transaction(ctx context.Context, apply func(*sql.Tx) error) (err error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	return s.transactionLocked(ctx, apply, true)
}

func (s *Store) transactionAfterCommit(ctx context.Context, apply func(*sql.Tx) error, afterCommit func()) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	if err := s.transactionLocked(ctx, apply, true); err != nil {
		return err
	}
	if afterCommit != nil {
		afterCommit()
	}
	return nil
}

func (s *Store) transactionLocked(ctx context.Context, apply func(*sql.Tx) error, metadata bool) (err error) {
	if s.closed {
		return ErrUnavailable
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return transactionBoundary(err)
	}
	defer func() { err = errors.Join(err, transactionBoundary(conn.Close())) }()
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return transactionBoundary(err)
	}
	var enabled int
	if err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return transactionBoundary(err)
	}
	if enabled != 1 {
		return transactionBoundary(errors.New("Studio foreign keys unavailable"))
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return transactionBoundary(err)
	}
	defer func() {
		if e := tx.Rollback(); e != nil && !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, transactionBoundary(e))
		}
	}()
	var before int64
	if metadata {
		before = s.metadataWriteCount(ctx, tx)
	}
	s.metadataPending = 0
	if err = apply(tx); err != nil {
		return err
	}
	var changes bool
	if metadata {
		changes = s.metadataChanged(ctx, tx, before)
	}
	if err := tx.Commit(); err != nil {
		return transactionBoundary(err)
	}
	s.publishMetadataChanges(changes)
	return nil
}

// Shutdown drains admitted access without closing the borrowed database.
func (s *Store) Shutdown() {
	s.writer.Lock()
	if s.closed {
		s.writer.Unlock()
		return
	}
	s.closed = true
	s.closeMetadataChanges()
	subscriptions := make([]*RunLogSubscription, 0, len(s.subscriptions))
	for subscription := range s.subscriptions {
		subscriptions = append(subscriptions, subscription)
	}
	s.writer.Unlock()
	for _, subscription := range subscriptions {
		subscription.Cancel()
	}
	s.subscriptionWG.Wait()
}
