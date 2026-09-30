package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// WorkContextSelection is Flow's current choice; preparation is Studio-owned.
type WorkContextSelection struct {
	WorkflowRun, Purpose, ContextKey, Session                 string
	Revision                                                  uint64
	CommandID, Preparation                                    string
	HandoffDigest                                             [32]byte
	ContextSourceRun, WorkspaceSourceRun, AccountingSourceRun string
}

// SelectWorkContextCommand is supplied by trusted Bridge composition only after
// Studio has sealed the preparation and native owners ended the source writer.
type SelectWorkContextCommand struct {
	Project                                 ProjectKey
	CommandID                               string
	Request                                 ExecutionRequest
	Expected                                WorkContextSelection
	Preparation, Session                    string
	HandoffDigest                           [32]byte
	SourceResultDigest                      [32]byte
	WriterEnded                             bool
	WorkspaceSourceRun, AccountingSourceRun string
	WorkspaceEvidence                       [32]byte
	Fresh                                   bool
	Reason                                  string
}

func (r Root) SelectWorkContext(ctx context.Context, c SelectWorkContextCommand) (out WorkContextSelection, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	q := c.Request
	if q.Project != c.Project || blank(q.ContextKey) || blank(q.SessionPurpose) || blank(c.Session) || blank(c.Preparation) || c.HandoffDigest == ([32]byte{}) {
		return out, ErrWorkUnit
	}
	digest := commandDigest("select_work_context", c)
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
		if e = validateWorkContextSelection(ctx, tx, c); e != nil {
			return e
		}
		out, e = applyWorkContextSelection(ctx, tx, c)
		if e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, q.WorkflowRun, q.RunID, digest, out)
	})
	return out, err
}

// QueryWorkContextSelection is a pointer read. It never repairs or prepares.
func (r Root) QueryWorkContextSelection(ctx context.Context, project ProjectKey, workflow, purpose, key string) (out WorkContextSelection, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		out, err = readWorkContextSelection(ctx, tx, project, workflow, purpose, key)
		return err
	})
	return
}

// WorkContextAdmission authenticates an exact bound selection for this claim.
func (r Root) WorkContextAdmission(ctx context.Context, q ExecutionRequest) (out WorkContextSelection, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if e := r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); e != nil {
			return e
		}
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT selection FROM flow_work_context_admissions WHERE project=? AND execution_id=?`, q.Project, q.RunID).Scan(&raw); e != nil {
			return e
		}
		return json.Unmarshal(raw, &out)
	})
	return
}

func readWorkContextSelection(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow, purpose, key string) (out WorkContextSelection, err error) {
	var digest []byte
	out.WorkflowRun, out.Purpose, out.ContextKey = workflow, purpose, key
	err = tx.QueryRowContext(ctx, `SELECT session_id,selection_revision,selection_command,preparation,handoff_digest,context_source,workspace_source,accounting_source FROM flow_workflow_session_sources WHERE project=? AND workflow_id=? AND purpose=? AND context_key=?`, project, workflow, purpose, key).Scan(&out.Session, &out.Revision, &out.CommandID, &out.Preparation, &digest, &out.ContextSourceRun, &out.WorkspaceSourceRun, &out.AccountingSourceRun)
	if err == nil && len(digest) != len(out.HandoffDigest) {
		return out, ErrStaleRun
	}
	copy(out.HandoffDigest[:], digest)
	return
}

func validateWorkContextSelection(ctx context.Context, tx *sql.Tx, c SelectWorkContextCommand) error {
	q := c.Request
	if _, _, err := ownerContinuationAdmission(ctx, tx, q.Project, q.Goal, q.Task); err != nil {
		return err
	}
	current, err := readWorkContextSelection(ctx, tx, q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey)
	if errors.Is(err, sql.ErrNoRows) {
		if c.Expected.Revision != 0 || c.Expected.Session != "" || q.ContextSourceRun != "" || c.Fresh || [2]string{c.WorkspaceSourceRun, c.AccountingSourceRun} != [2]string{q.WorkspaceSourceRun, q.AccountingSourceRun} {
			return ErrStaleRun
		}
		return nil
	}
	if err != nil {
		return err
	}
	if current != c.Expected {
		return ErrStaleRun
	}
	if !c.Fresh {
		if c.Session != current.Session || c.Preparation != current.Preparation || c.HandoffDigest != current.HandoffDigest {
			return ErrStaleRun
		}
		return nil
	}
	return validateFreshWorkContextSource(ctx, tx, c, current)
}

func validateFreshWorkContextSource(ctx context.Context, tx *sql.Tx, c SelectWorkContextCommand, current WorkContextSelection) error {
	q := c.Request
	if c.Session == current.Session || blank(c.Reason) || !c.WriterEnded || c.WorkspaceEvidence == ([32]byte{}) || c.WorkspaceSourceRun != current.ContextSourceRun || c.AccountingSourceRun == "" {
		return ErrResumeDenied
	}
	var raw []byte
	var digest []byte
	if err := tx.QueryRowContext(ctx, `SELECT result,result_digest FROM flow_execution_observations WHERE project=? AND run_id=?`, q.Project, current.ContextSourceRun).Scan(&raw, &digest); err != nil {
		return err
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil || result.EffectState != "settled" || !equalDigest(digest, c.SourceResultDigest) {
		return ErrResumeDenied
	}
	var held int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations o WHERE project=? AND run_id=? AND `+executionOperationLocalHold, q.Project, current.ContextSourceRun).Scan(&held)
	if err == nil && held != 0 {
		return ErrResumeDenied
	}
	return err
}
