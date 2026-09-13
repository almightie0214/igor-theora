package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
)

// WorkspaceRecoverySource binds a stopped pre-admission Implement allocation.
// Its workspace operation and quarantined slot remain held during Git
// reconciliation. It is not an execution claim and cannot authorize model work.
type WorkspaceRecoverySource struct {
	Request       ExecutionRequest
	ResultDigest  [32]byte
	Repository    string
	AllocationRun string
}

func (r Root) ReadWorkspaceRecoverySource(ctx context.Context, project ProjectKey, run string) (out WorkspaceRecoverySource, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readWorkspaceRecoverySource(ctx, tx, project, run)
		return e
	})
	return out, err
}

func readWorkspaceRecoverySource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (out WorkspaceRecoverySource, err error) {
	var raw, result, digest []byte
	err = tx.QueryRowContext(ctx, `SELECT o.claim,o.effect_key,r.result,r.result_digest FROM flow_execution_operations o
 JOIN flow_runs r ON r.project=o.project AND r.id=o.run_id
 JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token
 WHERE o.project=? AND o.run_id=? AND o.operation_id='workspace' AND o.state IN ('unknown','settled')
 AND r.state='suspended' AND s.state='quarantined'`, project, run).Scan(&raw, &out.Repository, &result, &digest)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out.Request) != nil || len(digest) != 32 {
		return out, ErrInvalidResult
	}
	copy(out.ResultDigest[:], digest)
	q := out.Request
	if err = validateWorkspaceRecoveryNode(ctx, tx, q, project, run, result); err != nil {
		return out, err
	}
	if err = validateGateStoppedResources(ctx, tx, q, q.Resources); err != nil {
		return out, err
	}
	if err = validateWorkspaceRecoveryEffects(ctx, tx, q); err != nil {
		return out, err
	}
	previous, err := readRecoveredWorkspace(ctx, tx, q)
	if err == nil {
		out.AllocationRun = previous.Source.Request.RunID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	return out, nil
}

func validateWorkspaceRecoveryNode(ctx context.Context, tx *sql.Tx, q ExecutionRequest, project ProjectKey, run string, result []byte) error {
	var c SettleCommand
	if json.Unmarshal(result, &c) != nil || !workspaceRecoveryResultMatches(c, q, project, run) {
		return ErrResumeDenied
	}
	_, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, 1)
	if err != nil {
		return err
	}
	binding, ok := developmentBinding(graph, q.Node)
	if !ok || binding.Stage != DevelopmentImplement || binding.Retired || graph.Revision != q.ExecutionGraph {
		return ErrResumeDenied
	}
	latest := false
	for _, n := range snapshot.Nodes {
		if n.ID == q.Node && n.RunID == run && n.State == NodeParked {
			latest = true
		}
	}
	if !latest {
		return ErrResumeDenied
	}
	return nil
}

func workspaceRecoveryResultMatches(c SettleCommand, q ExecutionRequest, project ProjectKey, run string) bool {
	return c.Class == "effect_unknown" && c.EffectState == "unknown" && c.Project == project && c.RunID == run && c.Epoch == q.Epoch && c.ClaimToken == q.ClaimToken && q.Project == project && q.RunID == run
}

func validateWorkspaceRecoveryEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	unknown, err := unresolvedCalls(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	if unknown {
		return ErrIntegrationReconciliationRequired
	}
	var others int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id!='workspace'`, q.Project, q.RunID).Scan(&others)
	if err != nil {
		return err
	}
	if others != 0 {
		return ErrIntegrationReconciliationRequired
	}
	return nil
}

// ValidateWorkspaceRecovery rechecks the stopped reservation immediately before
// Studio mutation and receipt sealing. No DB transaction crosses the Git effect.
func (r Root) ValidateWorkspaceRecovery(ctx context.Context, source WorkspaceRecoverySource, path string) error {
	current, err := r.ReadWorkspaceRecoverySource(ctx, source.Request.Project, source.Request.RunID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, source) {
		return ErrStaleRun
	}
	wanted, err := normalizeResourceScope(ExecutionResources{WritePaths: []string{filepath.Dir(path)}, OperationKeys: []string{source.Repository}})
	if err != nil {
		return err
	}
	return validateResourceCoverage(source.Request.Resources, wanted)
}

type WorkspaceRecoveryReceipt struct {
	Source WorkspaceRecoverySource
	Path   string
	Digest [32]byte
}

// ConfirmWorkspaceRecovery accepts the trusted Studio ownership receipt after
// the adapter proves no model admission exists. It records evidence in existing
// command/operation receipts, releases only this slot and makes the same Node
// eligible for a fresh claim. Original result, intent and Git files are retained.
func (r Root) ConfirmWorkspaceRecovery(ctx context.Context, c WorkspaceRecoveryReceipt) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if c.Digest == ([32]byte{}) {
		return ErrInvalidResult
	}
	wanted, err := normalizeResourceScope(ExecutionResources{WritePaths: []string{filepath.Dir(c.Path)}, OperationKeys: []string{c.Source.Repository}})
	if err != nil {
		return err
	}
	q := c.Source.Request
	id := "workspace-recovered-" + q.RunID
	digest := commandDigest("workspace_recovered", c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var prior WorkspaceRecoveryReceipt
		found, err := loadCommandReceipt(ctx, tx, q.Project, id, digest, &prior)
		if err != nil || found {
			return err
		}
		source, err := readWorkspaceRecoverySource(ctx, tx, q.Project, q.RunID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(source, c.Source) {
			return ErrStaleRun
		}
		if err = validateResourceCoverage(q.Resources, wanted); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_confirmations VALUES(?,?,'workspace',?,?)`, q.Project, q.RunID, c.Digest[:], canonicalJSON(q)); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id='workspace'`, q.Project, q.RunID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM flow_slots WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='quarantined'`, q.Project, q.RunID, q.Epoch, q.ClaimToken); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE flow_nodes SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, canonicalJSON([]DecisionReason{{Code: "workspace_recovered"}}), q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node); err != nil {
			return err
		}
		if err = persistCommand(ctx, tx, q.Project, id, string(q.Node), q.RunID, digest, c); err != nil {
			return err
		}
		return settleProjections(ctx, tx, q, r.store.runtime.policy.Capacity)
	})
}

// RecoveredWorkspace follows only the current claim's sealed predecessor chain;
// configuration changes cannot allocate a replacement around the old workspace.
func (r Root) RecoveredWorkspace(ctx context.Context, q ExecutionRequest) (out WorkspaceRecoveryReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		var e error
		out, e = readRecoveredWorkspace(ctx, tx, q)
		return e
	})
	return out, err
}

func readRecoveredWorkspace(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (WorkspaceRecoveryReceipt, error) {
	for _, run := range q.ReplacedRuns {
		out, err := readWorkspaceRecovery(ctx, tx, q.Project, run)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, err
		}
		p := out.Source.Request
		if p.RunID != run || p.Project != q.Project || p.Goal != q.Goal || p.Task != q.Task || p.Node != q.Node || p.ExecutorKey != q.ExecutorKey {
			return out, ErrStaleRun
		}
		return out, nil
	}
	return WorkspaceRecoveryReceipt{}, sql.ErrNoRows
}

// WorkspaceRecovery reads the existing immutable command receipt for safe API
// retries, including after the next claim has already started.
func (r Root) WorkspaceRecovery(ctx context.Context, project ProjectKey, run string) (out WorkspaceRecoveryReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readWorkspaceRecovery(ctx, tx, project, run)
		return e
	})
	return out, err
}

func readWorkspaceRecovery(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (out WorkspaceRecoveryReceipt, err error) {
	var raw, digest, claim []byte
	err = tx.QueryRowContext(ctx, `SELECT r.result_identity,c.receipt_digest,c.current_claim FROM flow_receipts r
 JOIN flow_execution_operation_confirmations c ON c.project=r.project AND c.run_id=? AND c.operation_id='workspace'
 JOIN flow_execution_operations o ON o.project=c.project AND o.run_id=c.run_id AND o.operation_id=c.operation_id AND o.state='settled'
 WHERE r.project=? AND r.command_id=?`, run, project, "workspace-recovered-"+run).Scan(&raw, &digest, &claim)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil || !bytes.Equal(out.Digest[:], digest) || !bytes.Equal(canonicalJSON(out.Source.Request), claim) || out.Path == "" || out.Source.Request.Project != project || out.Source.Request.RunID != run {
		return out, ErrInvalidResult
	}
	return out, nil
}

// Historical results remain immutable. Readers use the exact owner confirmation
// when interpreting their effects, never the absence of a released slot/scope.
func workspaceRecoveryConfirmed(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, digest []byte) (bool, error) {
	receipt, err := readWorkspaceRecovery(ctx, tx, project, run)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return equalDigest(digest, receipt.Source.ResultDigest), nil
}
