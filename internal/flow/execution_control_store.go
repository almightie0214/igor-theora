package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func persistExecutionControl(ctx context.Context, tx *sql.Tx, receipt ExecutionControlReceipt) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_controls(project,revision,command_id,control) VALUES(?,?,?,?)
 ON CONFLICT(project) DO UPDATE SET revision=excluded.revision,command_id=excluded.command_id,control=excluded.control`, receipt.Project, receipt.Revision, receipt.CommandID, canonicalJSON(receipt))
	return err
}

func loadExecutionControl(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionControlReceipt, error) {
	out := ExecutionControlReceipt{Project: project}
	var revision uint64
	var command string
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,command_id,control FROM flow_execution_controls WHERE project=?`, project).Scan(&revision, &command, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(data, &out); err != nil {
		return ExecutionControlReceipt{}, err
	}
	digest := out.Digest
	out.Digest = [32]byte{}
	expected := commandDigest("execution_control_snapshot", out)
	out.Digest = digest
	if out.Project != project || out.Revision != revision || out.CommandID != command || revision == 0 || digest != expected {
		return ExecutionControlReceipt{}, &IntegrityError{Detail: "execution control identity or digest mismatch"}
	}
	return out, nil
}

// ExecutionControlQuery separates the durable admission switch from live drain
// evidence. ExistingRuns includes all Project running/quarantined ownership, even
// outside current scope. Empty runs is not a Goal/scope success verdict.
type ExecutionControlQuery struct {
	Control       ExecutionControlReceipt
	ScopeRevision uint64
	ExistingRuns  []ScopeExistingRun
}

// QueryExecutionControl is read-only and available before Initialize on reopen.
// Receipt and drain evidence are observed together, not assembled across queries.
func (r Root) QueryExecutionControl(ctx context.Context, caller ExecutionControlCaller, project ProjectKey) (out ExecutionControlQuery, err error) {
	if err = caller.validate(project); err != nil {
		return out, err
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
	out.Control, err = loadExecutionControl(ctx, tx, project)
	if err != nil {
		return out, err
	}
	scope, err := loadExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	out.ScopeRevision = scope.Revision
	out.ExistingRuns, err = loadScopeExistingRuns(ctx, tx, project)
	members := make(map[ScopeTaskRef]bool)
	for _, member := range scope.Members {
		members[member] = true
	}
	for i := range out.ExistingRuns {
		out.ExistingRuns[i].Included = members[out.ExistingRuns[i].Ref]
	}
	return out, err
}
