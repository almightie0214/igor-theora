package incident

import (
	"context"
	"database/sql"
	"errors"
	"sync"
)

type IncidentState string

const (
	IncidentOpen          IncidentState = "open"
	IncidentInvestigating IncidentState = "investigating"
)

// ConflictIncidents borrows a Maestro-owned SQLite DB, not Bridge's database.
// The composition owns database lifetime and exclusive directory ownership.
// Transactions contain local persistence only, never peer calls or model work.
type ConflictIncidents struct {
	db     *sql.DB
	writer sync.Mutex
}

func OpenConflictIncidents(ctx context.Context, db *sql.DB) (*ConflictIncidents, error) {
	if db == nil {
		return nil, errors.New("Maestro requires an incident database")
	}
	s := &ConflictIncidents{db: db}
	err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, investigationSchema+taskCompletionSchema)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *ConflictIncidents) write(ctx context.Context, apply func(*sql.Tx) error) (err error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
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
