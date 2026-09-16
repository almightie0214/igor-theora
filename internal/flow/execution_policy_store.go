package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func persistExecutionPolicy(ctx context.Context, tx *sql.Tx, receipt ExecutionPolicyReceipt) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_policies(project,revision,command_id,approval) VALUES(?,?,?,?)`, receipt.Project, receipt.Revision, receipt.CommandID, canonicalJSON(receipt))
	return err
}

func loadExecutionPolicy(ctx context.Context, tx *sql.Tx, project ProjectKey, revision uint64) (ExecutionPolicyReceipt, error) {
	out := ExecutionPolicyReceipt{Project: project}
	var storedRevision uint64
	var command string
	var data []byte
	var err error
	if revision == 0 {
		err = tx.QueryRowContext(ctx, `SELECT revision,command_id,approval FROM flow_execution_policies WHERE project=? ORDER BY revision DESC LIMIT 1`, project).Scan(&storedRevision, &command, &data)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT revision,command_id,approval FROM flow_execution_policies WHERE project=? AND revision=?`, project, revision).Scan(&storedRevision, &command, &data)
	}
	if errors.Is(err, sql.ErrNoRows) {
		if revision != 0 {
			return out, ErrNotFound
		}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(data, &out); err != nil {
		return ExecutionPolicyReceipt{}, err
	}
	digest := out.Digest
	out.Digest = [32]byte{}
	expected := commandDigest("execution_policy_snapshot", out)
	out.Digest = digest
	if out.Project != project || out.Revision != storedRevision || out.CommandID != command || storedRevision == 0 || digest != expected {
		return ExecutionPolicyReceipt{}, &IntegrityError{Detail: "execution policy identity or digest mismatch"}
	}
	return out, nil
}

// QueryExecutionPolicy returns the exact approved receipt (zero requests latest).
// Historical revisions are addressable after reconnect and before runtime recovery.
// No query receipt/event is written: repeated reads of a revision are identical.
func (r Root) QueryExecutionPolicy(ctx context.Context, caller ExecutionPolicyCaller, project ProjectKey, revision uint64) (out ExecutionPolicyReceipt, err error) {
	if err = caller.validate(project); err != nil {
		return out, err
	}
	if revision > 1<<63-1 {
		return out, ErrNotFound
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
	return loadExecutionPolicy(ctx, tx, project, revision)
}

// executionPolicyAdmission is consumed inside the claim transaction,
// never as an out-of-transaction permission. Global RuntimePolicy capacity and
// resource checks still apply independently. Project limits count current-epoch
// active ownership; quarantined and stale-epoch slots retain resource evidence
// without consuming local executor capacity. Nothing releases their resources.
// The returned immutable revision is the new Run's policy snapshot; it is not a
// BudgetReference authorizing a refill or a change to retry accounting lineage.
func executionPolicyAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionPolicyReceipt, string, error) {
	policy, available, err := loadExecutionPolicyAvailability(ctx, tx, project)
	if err != nil {
		return policy, "", err
	}
	return policy, executionPolicyWait(policy, available), nil
}

// Preview and admission consume the same Project-wide ledger, not selected Goals.
func loadExecutionPolicyAvailability(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionPolicyReceipt, int, error) {
	policy, err := loadExecutionPolicy(ctx, tx, project, 0)
	if err != nil {
		return policy, 0, err
	}
	var used int
	used, err = activeExecutionSlots(ctx, tx, project, "", 0)
	return policy, max(0, policy.Limits.Concurrency-used), err
}

func activeExecutionSlots(ctx context.Context, tx *sql.Tx, project ProjectKey, excludedRun string, epoch int64) (int, error) {
	var used int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_slots
 WHERE state='active' AND epoch=COALESCE(NULLIF(?,0),(SELECT max(epoch) FROM flow_epochs))
 AND (?='' OR project=?) AND (?='' OR run_id!=?)`, epoch, project, project, excludedRun, excludedRun).Scan(&used)
	return used, err
}

func executionPolicyWait(policy ExecutionPolicyReceipt, available int) string {
	if policy.Revision == 0 {
		return "execution_policy_required"
	}
	for _, value := range policy.Limits.Budget.values() {
		if value != nil && *value == 0 {
			return "execution_budget_exhausted"
		}
	}
	if available == 0 {
		return "capacity_wait"
	}
	return ""
}
