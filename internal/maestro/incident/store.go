package incident

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type IncidentState string

const (
	IncidentOpen          IncidentState = "open"
	IncidentInvestigating IncidentState = "investigating"
)

var ErrConflictIncident = errors.New("conflict incident binding mismatch")

// ConflictIncident is semantic recovery state, never supervisor health state.
// Command is sealed before crossing the Flow boundary; Analysis is its receipt.
// An analyzed proposal does not resolve the incident or authorize repair.
type ConflictIncident struct {
	Identity string
	Source   flow.IntegrationConflictNotification
	State    IncidentState
	Command  *flow.RequestConflictAnalysisCommand
	Analysis *flow.ConflictAnalysisReceipt
}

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
		_, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS maestro_conflict_incidents (
			project TEXT NOT NULL, source TEXT NOT NULL, identity TEXT NOT NULL UNIQUE,
			evidence BLOB NOT NULL, PRIMARY KEY(project,source));
			CREATE TABLE IF NOT EXISTS maestro_conflict_repairs (
			project TEXT NOT NULL, source TEXT NOT NULL, command BLOB NOT NULL,
				receipt BLOB, PRIMARY KEY(project,source));`+prerequisiteSchema+investigationSchema)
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

func incidentIdentity(project flow.ProjectKey, source string) string {
	raw, _ := json.Marshal([]string{"maestro_conflict", string(project), source})
	digest := sha256.Sum256(raw)
	return "conflict/" + hex.EncodeToString(digest[:])
}

func (s *ConflictIncidents) accept(ctx context.Context, project flow.ProjectKey, n flow.IntegrationConflictNotification) error {
	if n.Project != project || n.Identity == "" || n.Goal == "" || n.Task == "" {
		return ErrConflictIncident
	}
	id := incidentIdentity(project, n.Identity)
	if n.Receipt != nil && *n.Receipt != (flow.IntegrationConflictReceipt{Identity: n.Identity, Revision: n.Revision, Incident: id}) {
		return ErrConflictIncident
	}
	n.Receipt = nil // Delivery acknowledgment is not immutable source evidence.
	item := ConflictIncident{Identity: id, Source: n, State: IncidentOpen}
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO maestro_conflict_incidents(project,source,identity,evidence) VALUES(?,?,?,?) ON CONFLICT(project,source) DO NOTHING", project, n.Identity, id, raw); err != nil {
			return err
		}
		stored, err := readIncident(ctx, tx, project, n.Identity)
		if err != nil {
			return err
		}
		want, _ := json.Marshal(n)
		got, _ := json.Marshal(stored.Source)
		if string(want) != string(got) || stored.Identity != id {
			return ErrConflictIncident
		}
		return nil
	})
}

type incidentReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readIncident(ctx context.Context, db incidentReader, project flow.ProjectKey, source string) (out ConflictIncident, err error) {
	var raw []byte
	err = db.QueryRowContext(ctx, "SELECT evidence FROM maestro_conflict_incidents WHERE project=? AND source=?", project, source).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, flow.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

func (s *ConflictIncidents) Query(ctx context.Context, project flow.ProjectKey, source string) (ConflictIncident, error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	return readIncident(ctx, s.db, project, source)
}

func saveIncident(ctx context.Context, tx *sql.Tx, item ConflictIncident) error {
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE maestro_conflict_incidents SET evidence=? WHERE project=? AND source=?", raw, item.Source.Project, item.Source.Identity)
	return err
}

// sealCommand returns the first persisted request even if another consumer read
// a newer graph revision concurrently. Unknown commits always replay that request.
func (s *ConflictIncidents) sealCommand(ctx context.Context, c flow.RequestConflictAnalysisCommand) (out ConflictIncident, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readIncident(ctx, tx, c.Project, c.Notification)
		if e != nil {
			return e
		}
		if out.Command != nil {
			return nil
		}
		out.Command = &c
		return saveIncident(ctx, tx, out)
	})
	return out, err
}

func (s *ConflictIncidents) sealAnalysis(ctx context.Context, item ConflictIncident, receipt flow.ConflictAnalysisReceipt) error {
	if receipt.Notification != item.Source.Identity || receipt.Node == "" || receipt.Revision.Revision == 0 {
		return ErrConflictIncident
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		stored, err := readIncident(ctx, tx, item.Source.Project, item.Source.Identity)
		if err != nil {
			return err
		}
		if stored.Command == nil || item.Command == nil || *stored.Command != *item.Command {
			return ErrConflictIncident
		}
		if stored.Analysis != nil && *stored.Analysis != receipt {
			return fmt.Errorf("%w: analysis receipt", ErrConflictIncident)
		}
		stored.Analysis = &receipt
		stored.State = IncidentInvestigating
		return saveIncident(ctx, tx, stored)
	})
}
