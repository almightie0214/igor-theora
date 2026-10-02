package studio

import (
	"context"
	"database/sql"
	"errors"
)

// Contextless attempts do not erase the selected Session's authenticated head.
// Follow only immutable, explicitly selected sources; the current head is never
// a substitute for a source. Publication still authenticates the exact writer.
func retainedAdmissionSessionSource(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot) (*SessionHead, error) {
	q := a.Origin.WorkExecution
	seen := make(map[AgentRunID]bool)
	for source := q.ContextSourceRun; source != ""; {
		previous, err := replacementManifest(ctx, tx, q.Project, source)
		if err != nil {
			return nil, err
		}
		p := previous.Admission.Origin.WorkExecution
		if seen[previous.ID] || previous.Admission.Session != a.Session || !sameWorkTask(*q, p) || p.ContextKey != q.ContextKey {
			return nil, ErrConflict
		}
		seen[previous.ID] = true
		var head SessionHead
		err = tx.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_ledger l ON l.session_id=s.id WHERE s.id=? AND l.run_id=? ORDER BY l.revision DESC LIMIT 1`, a.Session, previous.ID).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
		if err == nil {
			return &head, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if previous.Admission.SessionSource != nil {
			return validateRetainedSessionSource(ctx, tx, a.Session, *previous.Admission.SessionSource)
		}
		source = p.ContextSourceRun
	}
	return nil, nil
}

func validateRetainedSessionSource(ctx context.Context, tx *sql.Tx, session string, expected SessionHead) (*SessionHead, error) {
	if expected.Session != session {
		return nil, ErrConflict
	}
	var head SessionHead
	err := tx.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_ledger l ON l.session_id=s.id WHERE s.id=? AND l.revision=? AND l.run_id=?`, session, expected.Revision, expected.Run).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
	if err != nil {
		return nil, err
	}
	if head != expected {
		return nil, ErrConflict
	}
	return &head, nil
}
