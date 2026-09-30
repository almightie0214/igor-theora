package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// BindWorkContext advances only the source of an already selected admission.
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
	selected, err := readWorkContextSelection(ctx, tx, c.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey)
	if err != nil {
		return out, err
	}
	var boundRaw []byte
	if err = tx.QueryRowContext(ctx, `SELECT selection FROM flow_work_context_admissions WHERE project=? AND execution_id=?`, q.Project, q.RunID).Scan(&boundRaw); err != nil {
		return out, err
	}
	var bound WorkContextSelection
	if json.Unmarshal(boundRaw, &bound) != nil || bound.Session != selected.Session || bound.Revision != selected.Revision || bound.Preparation != selected.Preparation {
		return out, ErrStaleRun
	}
	prior, session := selected.ContextSourceRun, selected.Session
	if session != c.Session || prior != bound.ContextSourceRun && prior != q.RunID {
		return out, ErrStaleRun
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_workflow_session_sources SET execution_id=?,context_source=?,workspace_source=?,accounting_source=? WHERE project=? AND workflow_id=? AND purpose=? AND context_key=? AND context_source=? AND session_id=? AND selection_revision=?`, q.RunID,q.RunID, c.WorkspaceSourceRun, c.AccountingSourceRun, c.Project, q.WorkflowRun,q.SessionPurpose, q.ContextKey, prior, c.Session, selected.Revision)
	return out, err
}
