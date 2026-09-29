package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type sessionRecoveryContext struct {
	Reason, Workflow, SourceRun string
	Checkpoint                  json.RawMessage
}

func rebuiltSessionContext(admission AdmissionSnapshot) *sessionRecoveryContext {
	if admission.SessionRecoveryReason == "" || admission.SessionSource != nil {
		return nil
	}
	q := admission.Origin.WorkExecution
	return &sessionRecoveryContext{Reason: admission.SessionRecoveryReason, Workflow: q.WorkflowRun, SourceRun: q.ContextSourceRun, Checkpoint: q.Checkpoint}
}

// Recovery happens only during an admitted continuation, never while opening a
// store or reading status. Flow's direct source keeps workspace, checkpoint and
// accounting lineage even when the conversation head has been lost.
func recoverAdmissionSession(ctx context.Context, tx *sql.Tx, admission *AdmissionSnapshot) error {
	q := admission.Origin.WorkExecution
	if q.ContextSourceRun == "" {
		return nil
	}
	previous, err := replacementManifest(ctx, tx, q.Project, q.ContextSourceRun)
	if err != nil {
		return err
	}
	p := previous.Admission.Origin.WorkExecution
	if p == nil || p.WorkflowRun != q.WorkflowRun || p.SessionPurpose != q.SessionPurpose || p.Goal != q.Goal || p.Task != q.Task {
		return ErrConflict
	}
	var head SessionHead
	err = tx.QueryRowContext(ctx, `SELECT s.id,s.workflow,s.purpose,l.revision,l.run_id,l.view_id,l.generation FROM studio_sessions s JOIN studio_session_ledger l ON l.session_id=s.id WHERE s.id=? AND l.run_id=? ORDER BY l.revision DESC LIMIT 1`, admission.Session, previous.ID).Scan(&head.Session, &head.Workflow, &head.Purpose, &head.Revision, &head.Run, &head.View, &head.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		admission.SessionRecoveryReason = "session_context_unavailable_rebuilt_from_retained_work"
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_session_heads(session_id,revision) VALUES(?,?)`, head.Session, head.Revision); err != nil {
		return err
	}
	admission.SessionSource = &head
	admission.SessionRecoveryReason = "session_head_restored_from_source_ledger"
	return nil
}
