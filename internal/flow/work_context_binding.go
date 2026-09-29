package flow

import (
	"context"
	"database/sql"
	"errors"
)

// BindWorkContext is trusted composition after Studio authenticates an original
// admission. It records ordinary context reuse, never a new perspective choice.
type BindWorkContextCommand struct {
	Project             ProjectKey
	CommandID           string
	Request             ExecutionRequest
	Session             string
	WorkspaceSourceRun  string
	AccountingSourceRun string
}

type WorkContextBinding struct {
	WorkflowRun         string
	ContextKey          string
	Execution           string
	Session             string
	WorkspaceSourceRun  string
	AccountingSourceRun string
}

func (r Root) BindWorkContext(ctx context.Context, c BindWorkContextCommand) (out WorkContextBinding, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	q := c.Request
	if c.Project != q.Project || blank(c.Session) || blank(q.ContextKey) {
		return out, ErrWorkUnit
	}
	digest := commandDigest("bind_work_context", c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		if e = r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); e != nil {
			return e
		}
		if e = authenticateMaterialClaim(ctx, tx, q); e != nil {
			return e
		}
		out, e = bindCurrentWorkContext(ctx, tx, c)
		if e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, q.WorkflowRun, q.RunID, digest, out)
	})
	return out, err
}

func bindCurrentWorkContext(ctx context.Context, tx *sql.Tx, c BindWorkContextCommand) (WorkContextBinding, error) {
	q := c.Request
	out := WorkContextBinding{WorkflowRun: q.WorkflowRun, ContextKey: q.ContextKey, Execution: q.RunID, Session: c.Session, WorkspaceSourceRun: c.WorkspaceSourceRun, AccountingSourceRun: c.AccountingSourceRun}
	var prior, session string
	err := tx.QueryRowContext(ctx, `SELECT execution_id,session_id FROM flow_workflow_session_sources WHERE project=? AND workflow_id=? AND context_key=?`, c.Project, q.WorkflowRun, q.ContextKey).Scan(&prior, &session)
	if errors.Is(err, sql.ErrNoRows) {
		if q.ContextSourceRun != "" {
			return out, ErrStaleRun
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_workflow_session_sources VALUES(?,?,?,?,?,1,?,?)`, c.Project, q.WorkflowRun, q.ContextKey, q.RunID, c.Session, c.WorkspaceSourceRun, c.AccountingSourceRun)
		return out, err
	}
	if err != nil {
		return out, err
	}
	if session != c.Session || prior != q.ContextSourceRun && prior != q.RunID {
		return out, ErrStaleRun
	}
	if prior == q.RunID {
		return out, nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_workflow_session_sources SET execution_id=?,workspace_source=?,accounting_source=? WHERE project=? AND workflow_id=? AND context_key=? AND execution_id=? AND session_id=?`, q.RunID, c.WorkspaceSourceRun, c.AccountingSourceRun, c.Project, q.WorkflowRun, q.ContextKey, prior, c.Session)
	return out, err
}
