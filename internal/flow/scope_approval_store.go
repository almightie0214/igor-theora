package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
