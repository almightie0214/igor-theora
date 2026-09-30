package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// WorkSessionHandoff deliberately contains task facts and evidence, not a
// transcript. Context, retained code and accounting have independent sources.
type WorkSessionHandoff struct {
	Goal, Task, Reason                                       string
	Facts                                                    json.RawMessage
	SourceExecution, WorkspaceSourceRun, AccountingSourceRun string
	SourceHead                                               *SessionHead      `json:",omitempty"`
	Preservation                                             *WorkPreservation `json:",omitempty"`
	WriterEnded                                              bool
}

type PrepareWorkSessionCommand struct {
	Project, CommandID, WorkflowRun, Purpose, ContextKey string
	Session                                              string
	Fresh                                                bool
	Handoff                                              WorkSessionHandoff
}

type WorkSessionPreparation struct {
	ID, Project, CommandID, WorkflowRun, Purpose, ContextKey, Session string
	Digest                                                            [32]byte
	Fresh                                                             bool
	Handoff                                                           WorkSessionHandoff
}

// PrepareWorkSession commits metadata only. Native preservation happens before
// this command; preparation never authorizes or performs an external effect.
func (s *Store) PrepareWorkSession(ctx context.Context, c PrepareWorkSessionCommand) (out WorkSessionPreparation, err error) {
	for _, key := range []string{c.Project, c.CommandID, c.WorkflowRun, c.Purpose, c.ContextKey, c.Handoff.Goal, c.Handoff.Task} {
		if !validKey(key) {
			return out, ErrConflict
		}
	}
	if len(c.Handoff.Facts) == 0 || !json.Valid(c.Handoff.Facts) || len(c.Handoff.Facts) > MaxManifestBytes {
		return out, ErrConflict
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(raw)
	if err = json.Unmarshal(raw, &c); err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var saved []byte
		e := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_session_preparations WHERE project=? AND command_id=?`, c.Project, c.CommandID).Scan(&saved)
		if e == nil {
			if json.Unmarshal(saved, &out) != nil || out.Digest != digest {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = validateSessionPreparation(ctx, tx, c); e != nil {
			return e
		}
		out = WorkSessionPreparation{ID: fmt.Sprintf("session-preparation-%x", sha256.Sum256([]byte(c.Project+"/"+c.CommandID))), Project: c.Project, CommandID: c.CommandID, WorkflowRun: c.WorkflowRun, Purpose: c.Purpose, ContextKey: c.ContextKey, Session: c.Session, Digest: digest, Fresh: c.Fresh, Handoff: c.Handoff}
		if out.Session == "" {
			out.Session = fmt.Sprintf("session-%x", sha256.Sum256([]byte(out.ID)))
			if _, e = tx.ExecContext(ctx, `INSERT INTO studio_sessions VALUES(?,?,?,?,?)`, out.Session, c.Project, c.WorkflowRun, c.Purpose, c.ContextKey); e != nil {
				return e
			}
		}
		receipt, e := json.Marshal(out)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_session_preparations VALUES(?,?,?,?)`, c.Project, c.CommandID, out.ID, receipt)
		return e
	})
	return
}

func validateSessionPreparation(ctx context.Context, tx *sql.Tx, c PrepareWorkSessionCommand) error {
	if c.Fresh {
		return validateFreshSessionPreparation(ctx, tx, c)
	}
	if c.Session != "" {
		var workflow, purpose, key string
		if err := tx.QueryRowContext(ctx, `SELECT workflow,purpose,context_key FROM studio_sessions WHERE project=? AND id=?`, c.Project, c.Session).Scan(&workflow, &purpose, &key); err != nil {
			return err
		}
		if [3]string{workflow, purpose, key} != [3]string{c.WorkflowRun, c.Purpose, c.ContextKey} {
			return ErrConflict
		}
	}
	if h := c.Handoff.SourceHead; h != nil {
		if [3]string{h.Session, h.Workflow, h.Purpose} != [3]string{c.Session, c.WorkflowRun, c.Purpose} {
			return ErrConflict
		}
		var view string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_session_ledger WHERE session_id=? AND revision=? AND run_id=?`, h.Session, h.Revision, h.Run).Scan(&view); err != nil {
			return err
		}
		if view != h.View {
			return ErrConflict
		}
	}
	return nil
}

func validateFreshSessionPreparation(ctx context.Context, tx *sql.Tx, c PrepareWorkSessionCommand) error {
	if c.Session != "" || c.Handoff.SourceExecution == "" || !c.Handoff.WriterEnded || c.Handoff.Reason == "" || c.Handoff.SourceHead != nil {
		return ErrConflict
	}
	m, err := replacementManifest(ctx, tx, c.Project, c.Handoff.SourceExecution)
	if err != nil {
		return err
	}
	q := m.Admission.Origin.WorkExecution
	if q == nil {
		return ErrConflict
	}
	if [5]string{q.WorkflowRun, q.ContextKey, q.SessionPurpose, q.Goal, q.Task} != [5]string{c.WorkflowRun, c.ContextKey, c.Purpose, c.Handoff.Goal, c.Handoff.Task} {
		return ErrConflict
	}
	if p := c.Handoff.Preservation; p != nil && ([3]string{p.Workflow, p.ContextKey, c.Handoff.WorkspaceSourceRun} != [3]string{c.WorkflowRun, c.ContextKey, q.RunID}) {
		return ErrConflict
	}
	return nil
}

func loadSessionPreparation(ctx context.Context, tx *sql.Tx, project, id string) (out WorkSessionPreparation, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_session_preparations WHERE project=? AND id=?`, project, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

// QueryWorkSessionPreparation reads one immutable receipt without admission.
func (s *Store) QueryWorkSessionPreparation(ctx context.Context,project,id string) (out WorkSessionPreparation,err error) {
 err = s.transaction(ctx,func(tx *sql.Tx) error { out,err = loadSessionPreparation(ctx,tx,project,id); return err })
 return
}

func validateAdmissionSessionPreparation(ctx context.Context, tx *sql.Tx, a *AdmissionSnapshot) error {
	q := a.Origin.WorkExecution
	p, err := loadSessionPreparation(ctx, tx, q.Project, q.SessionPreparation)
	if err != nil {
		return err
	}
	if [6]string{p.Session, p.WorkflowRun, p.Purpose, p.ContextKey, p.Handoff.Goal, p.Handoff.Task} != [6]string{q.SelectedSession, q.WorkflowRun, q.SessionPurpose, q.ContextKey, q.Goal, q.Task} || p.Digest != q.SessionHandoffDigest || q.SelectionRevision == 0 || !validKey(q.SelectionCommand) {
		return ErrConflict
	}
	a.Session, a.SessionPreparation, a.SessionSelection = p.Session, &p, SessionSelectionBinding{Command: q.SelectionCommand, Revision: q.SelectionRevision}
	return bindAdmissionSessionSource(ctx, tx, a)
}

// Only admission may restore a missing head, using the exact selected source.
func bindAdmissionSessionSource(ctx context.Context, tx *sql.Tx, a *AdmissionSnapshot) error {
	q := a.Origin.WorkExecution
	if q.ContextSourceRun == "" {
		return nil
	}
	previous, err := replacementManifest(ctx, tx, q.Project, q.ContextSourceRun)
	if err != nil {
		return err
	}
	if previous.Admission.Session != a.Session || !sameWorkTask(*q, previous.Admission.Origin.WorkExecution) || previous.Admission.Origin.WorkExecution.ContextKey != q.ContextKey {
		return ErrConflict
	}
	var head SessionHead
	err = tx.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_ledger l ON l.session_id=s.id WHERE s.id=? AND l.run_id=? ORDER BY l.revision DESC LIMIT 1`, a.Session, previous.ID).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		a.SessionRecoveryReason = "session_context_unavailable_rebuilt_from_retained_work"
		return nil
	}
	if err != nil {
		return err
	}
	a.SessionSource = &head
	current, err := admissionSessionSource(ctx, tx, a.Session)
	if err != nil {
		return err
	}
	if current == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_session_heads VALUES(?,?)`, a.Session, head.Revision)
		a.SessionRecoveryReason = "session_head_restored_from_source_ledger"
	} else if *current != head {
		return ErrConflict
	}
	return err
}
