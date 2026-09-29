package studio

import (
	"context"
	"database/sql"
	"errors"
)

// Sessions own conversation identity; Agent Runs are execution attempts. The
// ledger refers to immutable Context Views instead of copying transcripts.
const sessionSchema = `
CREATE TABLE IF NOT EXISTS studio_sessions (
 id TEXT PRIMARY KEY, project TEXT NOT NULL, workflow TEXT NOT NULL,
 purpose TEXT NOT NULL, UNIQUE(project,workflow,purpose)
);
CREATE TABLE IF NOT EXISTS studio_session_attempts (
 run_id TEXT PRIMARY KEY REFERENCES studio_runs(run_id),
 session_id TEXT NOT NULL REFERENCES studio_sessions(id)
);
CREATE INDEX IF NOT EXISTS studio_session_attempts_session ON studio_session_attempts(session_id);
CREATE TABLE IF NOT EXISTS studio_session_ledger (
 session_id TEXT NOT NULL REFERENCES studio_sessions(id), revision INTEGER NOT NULL,
 run_id TEXT NOT NULL, view_id TEXT NOT NULL, generation INTEGER NOT NULL,
 PRIMARY KEY(session_id,revision), UNIQUE(run_id,view_id),
 FOREIGN KEY(run_id,view_id) REFERENCES studio_context_views(run_id,view_id)
);
CREATE TABLE IF NOT EXISTS studio_session_heads (
 session_id TEXT PRIMARY KEY REFERENCES studio_sessions(id), revision INTEGER NOT NULL,
 FOREIGN KEY(session_id,revision) REFERENCES studio_session_ledger(session_id,revision)
);
CREATE TRIGGER IF NOT EXISTS studio_session_ledger_no_update BEFORE UPDATE ON studio_session_ledger BEGIN SELECT RAISE(ABORT,'immutable session ledger'); END;
CREATE TRIGGER IF NOT EXISTS studio_session_ledger_no_delete BEFORE DELETE ON studio_session_ledger BEGIN SELECT RAISE(ABORT,'retained session ledger'); END;
`

type SessionHead struct {
	Session, Workflow, Purpose string
	Revision                   int64
	Run                        AgentRunID
	View                       string
	Generation                 uint64
}

func prepareAdmissionSession(ctx context.Context, tx *sql.Tx, admission *AdmissionSnapshot) error {
	var err error
	admission.Session, err = admitSession(ctx, tx, *admission.Origin.NodeRun)
	if err != nil {
		return err
	}
	admission.SessionSource, err = admissionSessionSource(ctx, tx, admission.Session, admission.Lane.Room.Project, admission.Origin.NodeRun.RunID)
	return err
}

func admitSession(ctx context.Context, tx *sql.Tx, request NodeRunRequest) (string, error) {
	if !validKey(request.WorkflowRun) || !validKey(request.SessionPurpose) {
		return "", ErrConflict
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM studio_sessions WHERE project=? AND workflow=? AND purpose=?`, request.Project, request.WorkflowRun, request.SessionPurpose).Scan(&id)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	id, err = newID("session-")
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_sessions VALUES(?,?,?,?)`, id, request.Project, request.WorkflowRun, request.SessionPurpose)
	return id, err
}

func recordSessionView(ctx context.Context, tx *sql.Tx, view ContextView) error {
	var session string
	if err := tx.QueryRowContext(ctx, `SELECT session_id FROM studio_session_attempts WHERE run_id=?`, view.Run).Scan(&session); err != nil {
		return err
	}
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT revision FROM studio_session_ledger WHERE run_id=? AND view_id=?`, view.Run, view.ID).Scan(&revision)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err = validateSessionWriter(ctx, tx, session, view.Run); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision),0)+1 FROM studio_session_ledger WHERE session_id=?`, session).Scan(&revision); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_session_ledger VALUES(?,?,?,?,?)`, session, revision, view.Run, view.ID, view.PagingGeneration); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_session_heads VALUES(?,?) ON CONFLICT(session_id) DO UPDATE SET revision=excluded.revision`, session, revision)
	return err
}

// SessionHead reads identity and the current committed ledger position only.
func (s *Store) SessionHead(ctx context.Context, project, session string) (SessionHead, error) {
	var head SessionHead
	err := s.db.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_heads h ON h.session_id=s.id JOIN studio_session_ledger l ON l.session_id=h.session_id AND l.revision=h.revision WHERE s.project=? AND s.id=?`, project, session).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
	return head, err
}

// SessionRunHead returns the final ledger position produced by an execution
// attempt; later attempts in the same Session cannot change this checkpoint.
func (s *Store) SessionRunHead(ctx context.Context, project string, run AgentRunID) (SessionHead, error) {
	var head SessionHead
	err := s.db.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_ledger l ON l.session_id=s.id WHERE s.project=? AND l.run_id=? ORDER BY l.revision DESC LIMIT 1`, project, run).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
	return head, err
}

func (s *Store) sessionContext(ctx context.Context, manifest RunManifest) (ContextView, error) {
	head := manifest.Admission.SessionSource
	if head == nil {
		return ContextView{}, sql.ErrNoRows
	}
	source, err := s.RunManifest(ctx, manifest.Admission.Lane.Room.Project, head.Run)
	if err != nil {
		return ContextView{}, err
	}
	return s.ContextView(ctx, source.Admission.Lane, head.Run, head.View)
}

func admissionSessionSource(ctx context.Context, tx *sql.Tx, session, project, nodeRun string) (*SessionHead, error) {
	// Replaying admission must retain the source chosen before its own first call.
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE project=? AND node_run=?`, project, nodeRun).Scan(&raw)
	if err == nil {
		var manifest RunManifest
		if err = decodeManifest("", raw, &manifest); err != nil {
			return nil, err
		}
		return manifest.Admission.SessionSource, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var head SessionHead
	err = tx.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_heads h ON h.session_id=s.id JOIN studio_session_ledger l ON l.session_id=h.session_id AND l.revision=h.revision WHERE s.id=?`, session).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &head, err
}
