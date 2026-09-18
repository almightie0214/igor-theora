package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
)

// WorkspaceOperationReceipt contains Studio-owned facts. It is a trusted port,
// not a public caller's assertion that model admission or effects are absent.
type WorkspaceOperationReceipt struct {
	Path             string
	Digest           [32]byte
	NoModelAdmission bool
}

// A completed allocation is evidence, not permission to restart canceled work.
// The existing Task wake binds the original result and current graph/control.
func requireWorkspaceResumeIntent(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	var state string
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT state,result FROM flow_runs WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&state, &raw); err != nil {
		return err
	}
	if state != "suspended" {
		return nil
	}
	var result SettleCommand
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if result.Reason != "cancelled" {
		return nil
	}
	_, err := readExecutionWake(ctx, tx, q.Project, q.RunID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrResumeDenied
	}
	return err
}

// AcceptWorkspaceOperation chooses the continuation inside the lifecycle owner.
// A stopped pre-admission Run requires sole-workspace evidence before a new Run
// becomes eligible. A crash with no result only settles the original operation;
// the ordinary scheduler must transfer that same Run under a new claim.
func (r Root) AcceptWorkspaceOperation(ctx context.Context, source ExecutionOperationSource, receipt WorkspaceOperationReceipt) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if source.Operation.ID != "workspace" || receipt.Digest == [32]byte{} || receipt.Path == "" {
		return ErrInvalidResult
	}
	if source.RunState == "suspended" && !receipt.NoModelAdmission {
		// Current admission is a continuation precondition, not a replacement ACK.
		return ErrResumeDenied
	}
	q := source.Request
	id := "workspace-operation-" + q.RunID
	if err := validateCommandIdentity(q.Project, id); err != nil {
		return err
	}
	digest := commandDigest("accept_workspace_operation", struct {
		Request ExecutionRequest
		Receipt WorkspaceOperationReceipt
	}{q, receipt})
	wanted, err := normalizeResourceScope(ExecutionResources{WritePaths: []string{filepath.Dir(receipt.Path)}, OperationKeys: []string{source.Operation.Key}})
	if err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var prior WorkspaceOperationReceipt
		found, err := loadCommandReceipt(ctx, tx, q.Project, id, digest, &prior)
		if err != nil || (found && source.RunState == "running") {
			return err
		}
		if found {
			return acceptPreviouslyConfirmedWorkspace(ctx, tx, source, receipt, r.store.runtime.policy.Capacity)
		}
		current, err := readExecutionOperationSource(ctx, tx, q.Project, q.RunID, "workspace")
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, source) {
			return ErrStaleRun
		}
		if err := validateResourceCoverage(q.Resources, wanted); err != nil {
			return err
		}
		if err := acceptWorkspaceOperation(ctx, tx, source, receipt, wanted, r.store.runtime.policy.Capacity); err != nil {
			return err
		}
		return persistCommand(ctx, tx, q.Project, id, string(q.Node), q.RunID, digest, receipt)
	})
}

func acceptPreviouslyConfirmedWorkspace(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource, receipt WorkspaceOperationReceipt, capacity int) error {
	q := source.Request
	accepted, err := readWorkspaceRecovery(ctx, tx, q.Project, q.RunID)
	if err == nil {
		if accepted.Path != receipt.Path || accepted.Digest != receipt.Digest || !reflect.DeepEqual(accepted.Source.Request, q) {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	current, err := readExecutionOperationSource(ctx, tx, q.Project, q.RunID, "workspace")
	if err != nil || !reflect.DeepEqual(current, source) {
		return errors.Join(ErrStaleRun, err)
	}
	workspace, err := readWorkspaceRecoverySource(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	return confirmWorkspaceRecovery(ctx, tx, WorkspaceRecoveryReceipt{Source: workspace, Path: receipt.Path, Digest: receipt.Digest}, q.Resources, capacity)
}

func acceptWorkspaceOperation(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource, receipt WorkspaceOperationReceipt, wanted ExecutionResources, capacity int) error {
	q := source.Request
	if source.RunState != "suspended" {
		return confirmExecutionOperation(ctx, tx, ConfirmExecutionOperationCommand{Project: q.Project, RunID: q.RunID, CommandID: "workspace-operation-" + q.RunID, Operation: source.Operation, Receipt: receipt.Digest, Source: &source})
	}
	workspace, err := readWorkspaceRecoverySource(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	return confirmWorkspaceRecovery(ctx, tx, WorkspaceRecoveryReceipt{Source: workspace, Path: receipt.Path, Digest: receipt.Digest}, wanted, capacity)
}
