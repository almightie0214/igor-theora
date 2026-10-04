package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func applyWorkContextSelection(ctx context.Context, tx *sql.Tx, c SelectWorkContextCommand) (WorkContextSelection, error) {
	q := c.Request
	out := c.Expected
	if c.Expected.Revision == 0 || c.Fresh {
		out = WorkContextSelection{WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Session: c.Session, Revision: c.Expected.Revision + 1, CommandID: c.CommandID, Preparation: c.Preparation, HandoffDigest: c.HandoffDigest, WorkspaceSourceRun: c.WorkspaceSourceRun, AccountingSourceRun: c.AccountingSourceRun}
		if !c.Fresh {
			out.ContextSourceRun = q.ContextSourceRun
		}
		source := out.ContextSourceRun
		if source == "" {
			source = q.RunID
		}
		if c.Expected.Revision == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO flow_workflow_session_sources(project,workflow_id,context_key,execution_id,session_id,selection_revision,workspace_source,accounting_source,purpose,selection_command,preparation,handoff_digest,context_source) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, q.Project, q.WorkflowRun, q.ContextKey, source, out.Session, out.Revision, out.WorkspaceSourceRun, out.AccountingSourceRun, out.Purpose, out.CommandID, out.Preparation, out.HandoffDigest[:], out.ContextSourceRun); err != nil {
				return out, err
			}
		} else {
			result, err := tx.ExecContext(ctx, `UPDATE flow_workflow_session_sources SET execution_id=?,session_id=?,selection_revision=?,workspace_source=?,accounting_source=?,selection_command=?,preparation=?,handoff_digest=?,context_source=? WHERE project=? AND workflow_id=? AND purpose=? AND context_key=? AND selection_revision=? AND session_id=?`, source, out.Session, out.Revision, out.WorkspaceSourceRun, out.AccountingSourceRun, out.CommandID, out.Preparation, out.HandoffDigest[:], out.ContextSourceRun, q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey, c.Expected.Revision, c.Expected.Session)
			if err != nil {
				return out, err
			}
			n, err := result.RowsAffected()
			if err != nil || n != 1 {
				return out, errors.Join(ErrStaleRun, err)
			}
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_work_context_admissions VALUES(?,?,?)`, q.Project, q.RunID, canonicalJSON(out))
	return out, err
}

func validateSelectedWorkClaim(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT selection FROM flow_work_context_admissions WHERE project=? AND execution_id=?`, project, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var bound WorkContextSelection
	if json.Unmarshal(raw, &bound) != nil {
		return ErrStaleRun
	}
	current, err := readWorkContextSelection(ctx, tx, project, bound.WorkflowRun, bound.Purpose, bound.ContextKey)
	if err != nil {
		return err
	}
	if current.Session != bound.Session || current.Revision != bound.Revision || current.CommandID != bound.CommandID || current.Preparation != bound.Preparation || current.HandoffDigest != bound.HandoffDigest {
		return ErrStaleRun
	}
	return nil
}
