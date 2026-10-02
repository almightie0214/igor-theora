package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"
)

// Read before resolving physical resources. Only writer is needed for this
// read-only lookup; the final admission transaction repeats it after resolution.
func (s *store) lookupScopeApprovalReceipt(ctx context.Context, c ApproveExecutionScopeCommand, digest [32]byte, out *ExecutionScopeReceipt) (found bool, err error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return false, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	return loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, out)
}

func persistExecutionScope(ctx context.Context, tx *sql.Tx, receipt ExecutionScopeReceipt) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_scopes(project,revision,command_id,approval) VALUES(?,?,?,?)
 ON CONFLICT(project) DO UPDATE SET revision=excluded.revision,command_id=excluded.command_id,approval=excluded.approval`, receipt.Project, receipt.Revision, receipt.CommandID, canonicalJSON(receipt))
	return err
}

func loadExecutionScope(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionScopeReceipt, error) {
	out := ExecutionScopeReceipt{Project: project}
	var revision uint64
	var command string
	var data []byte
	err := tx.QueryRowContext(ctx, "SELECT revision,command_id,approval FROM flow_execution_scopes WHERE project=?", project).Scan(&revision, &command, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(data, &out); err != nil {
		return ExecutionScopeReceipt{}, err
	}
	if out.Project != project || out.Revision != revision || out.CommandID != command || revision == 0 {
		return ExecutionScopeReceipt{}, &IntegrityError{Detail: "active execution scope identity mismatch"}
	}
	return out, nil
}

func currentExecutionScope(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionScopeReceipt, bool, error) {
	scope, err := loadExecutionScope(ctx, tx, project)
	if err != nil || !scope.Active || scope.Epoch == 0 {
		return scope, false, err
	}
	var epoch int64
	if err = tx.QueryRowContext(ctx, "SELECT epoch FROM flow_epochs ORDER BY epoch DESC LIMIT 1").Scan(&epoch); err != nil {
		return ExecutionScopeReceipt{}, false, err
	}
	return scope, scope.Epoch == epoch, nil
}

func deactivateExecutionScope(ctx context.Context, tx *sql.Tx, expected ExecutionScopeReceipt, reason string) error {
	scope, current, err := currentExecutionScope(ctx, tx, expected.Project)
	if err != nil || !current {
		return err
	}
	if scope.Epoch != expected.Epoch || scope.CommandID != expected.CommandID || scope.Revision != expected.Revision {
		return ErrExecutionStartStale
	}
	scope.Active = false
	scope.EndReason = reason
	scope.Revision++
	return persistExecutionScope(ctx, tx, scope)
}

// ExecutionStartFailure contains bounded owner diagnostics, never an error string.
type ExecutionStartFailure struct {
	ChildCall string
	Owner     string
	ErrorKind string
}

func (f *ExecutionStartFailure) valid() bool {
	return f == nil || slices.Contains([]string{"PlanTaskCompletionRecovery", "taskCompletionOwnerEvidence", "RecoverTaskCompletion"}, f.ChildCall) &&
		slices.Contains([]string{"flow", "studio", "crew", "bridge"}, f.Owner) &&
		slices.Contains([]string{"analysis_active", "development_expansion", "not_found", "revision_conflict", "stale_authority", "resume_blocked", "resume_denied", "studio_conflict", "cancelled", "deadline_exceeded", "owner_rejected"}, f.ErrorKind)
}

func (r Root) AbortExecutionStart(ctx context.Context, project ProjectKey, commandID string, failure *ExecutionStartFailure) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if !failure.valid() {
		return ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		scope, err := loadExecutionScope(ctx, tx, project)
		if err != nil {
			return err
		}
		exists, err := executionStartCommandExists(ctx, tx, project, commandID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrExecutionStartStale
		}
		if scope.CommandID == commandID {
			_, current, currentErr := currentExecutionScope(ctx, tx, project)
			if currentErr != nil {
				return currentErr
			}
			if current {
				if err = deactivateExecutionScope(ctx, tx, scope, "start_recovery_failed"); err != nil {
					return err
				}
			}
		}
		return recordExecutionStartAbort(ctx, tx, project, commandID, failure)
	})
}

func executionStartCommandExists(ctx context.Context, tx *sql.Tx, project ProjectKey, commandID string) (bool, error) {
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_events WHERE project=? AND json_extract(evidence,'$.Kind')='execution_start' AND json_extract(evidence,'$.CommandID')=?)`, project, commandID).Scan(&found)
	return found, err
}

func recordExecutionStartAbort(ctx context.Context, tx *sql.Tx, project ProjectKey, commandID string, failure *ExecutionStartFailure) error {
	var found bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='execution_start_aborted')`, project, commandID).Scan(&found); err != nil || found {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,entity_id,evidence) VALUES(?,?,?)", project, commandID, canonicalJSON(struct {
		Kind      string
		CommandID string
		Failure   *ExecutionStartFailure `json:",omitempty"`
	}{"execution_start_aborted", commandID, failure}))
	return err
}

func (r Root) ExecutionStartAborted(ctx context.Context, project ProjectKey, commandID string) (out bool, err error) {
	state, err := r.QueryExecutionStartReplayState(ctx, project, commandID)
	return state.Aborted, err
}

type ExecutionStartReplayState struct {
	Aborted              bool
	Scope                ExecutionScopeReceipt
	PendingRecoveryPaths []TaskCompletionPath
}

func (r Root) QueryExecutionStartReplayState(ctx context.Context, project ProjectKey, commandID string) (out ExecutionStartReplayState, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	if r.store.closed {
		return out, ErrRuntimeUnavailable
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var current bool
	out.Scope, current, err = currentExecutionScope(ctx, tx, project)
	out.Scope.Active = current
	if err != nil {
		return out, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='execution_start_aborted')`, project, commandID).Scan(&out.Aborted)
	if err == nil && !out.Aborted && current && out.Scope.CommandID == commandID {
		out.PendingRecoveryPaths, err = pendingExecutionStartRecoveryPaths(ctx, tx, out.Scope)
	}
	return out, err
}

// QueryExecutionScope returns durable approval, not current readiness or scope
// completion. It remains queryable before runtime recovery; preview requires it.
func (r Root) QueryExecutionScope(ctx context.Context, project ProjectKey) (out ExecutionScopeReceipt, err error) {
	if blank(project) || !utf8.ValidString(string(project)) {
		return out, invalid(InvalidScope, "scope.project", "valid Project identity required")
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	return loadExecutionScope(ctx, tx, project)
}
