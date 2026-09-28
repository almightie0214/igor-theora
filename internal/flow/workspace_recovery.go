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

// WorkspaceRecoverySource binds a stopped pre-admission Implement/Fix allocation.
// Its workspace operation and quarantined slot remain held during Git
// reconciliation. It is not an execution claim and cannot authorize model work.
type WorkspaceRecoverySource struct {
	Request           ExecutionRequest
	CurrentEpoch      int64
	CurrentClaimToken string
	ResultDigest      [32]byte
	Repository        string
	AllocationRun     string
	Stage             DevelopmentStage
	Assignment        *FixAssignment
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
	err = tx.QueryRowContext(ctx, `SELECT o.claim,o.effect_key,r.result,r.result_digest,r.epoch,r.claim_token FROM flow_execution_operations o
 JOIN flow_runs r ON r.project=o.project AND r.id=o.run_id
 JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token
 WHERE o.project=? AND o.run_id=? AND o.operation_id='workspace' AND o.state IN ('unknown','settled')
 AND r.state='suspended' AND s.state='quarantined'`, project, run).Scan(&raw, &out.Repository, &result, &digest, &out.CurrentEpoch, &out.CurrentClaimToken)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out.Request) != nil || len(digest) != 32 {
		return out, ErrInvalidResult
	}
	if err = authenticateOperationOrigin(ctx, tx, out.Request, raw); err != nil {
		return out, err
	}
	copy(out.ResultDigest[:], digest)
	q, err := readOperationRecoveryClaim(ctx, tx, out.Request, out.CurrentEpoch, out.CurrentClaimToken)
	if err != nil {
		return out, err
	}
	out.Stage, out.Assignment, err = validateWorkspaceRecoveryNode(ctx, tx, q, project, run, result)
	if err != nil {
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

func validateWorkspaceRecoveryNode(ctx context.Context, tx *sql.Tx, q ExecutionRequest, project ProjectKey, run string, result []byte) (DevelopmentStage, *FixAssignment, error) {
	var c SettleCommand
	if json.Unmarshal(result, &c) != nil || !workspaceRecoveryResultMatches(c, q, project, run) {
		return "", nil, ErrResumeDenied
	}
	_, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, 1)
	if err != nil {
		return "", nil, err
	}
	binding, ok := developmentBinding(graph, q.Node)
	if !ok || (binding.Stage != DevelopmentImplement && binding.Stage != DevelopmentFix) || binding.Retired || graph.Revision != q.ExecutionGraph {
		return "", nil, ErrResumeDenied
	}
	latest := false
	for _, n := range snapshot.Nodes {
		if n.ID == q.Node && n.RunID == run && n.State == NodeParked {
			latest = true
		}
	}
	if !latest {
		return "", nil, ErrResumeDenied
	}
	if binding.Stage == DevelopmentImplement {
		return binding.Stage, nil, nil
	}
	assignment, err := workspaceRecoveryAssignment(ctx, tx, q, graph, binding)
	return binding.Stage, assignment, err
}

// Fixed Artifact inputs and their accepted Review/Investigation authenticate
// the predecessor. Studio separately verifies the actual allocation and writer.
func workspaceRecoveryAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, graph ExecutionGraph, binding DevelopmentNodeBinding) (*FixAssignment, error) {
	m, err := readClaimDefinition(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	m, err = readClaimInputs(ctx, tx, q, m)
	if err != nil {
		return nil, err
	}
	a, err := DecodeFixAssignment(m.Inputs["assignment"].Payload)
	if err != nil {
		return nil, err
	}
	implementation := m.Inputs["implementation"]
	if a.Mode != OriginalImplementerResume || a.Round != binding.Round || a.Lineage.Project != string(q.Project) || a.Lineage.Goal != string(q.Goal) || a.Lineage.Task != string(q.Task) || a.Lineage.FinalizationNodeRun != implementation.Binding.ProducerRun || a.Lineage.ImplementationDigest != implementation.Digest {
		return nil, ErrInvalidResult
	}
	if a.Conflict != nil {
		err = authenticateConflictFixSource(ctx, tx, q, graph, binding, m, a)
	} else {
		err = authenticateWorkspaceReviewAssignment(ctx, tx, q, graph, binding, m, a)
	}
	if err != nil {
		return nil, err
	}
	if err := validateWorkspacePredecessor(ctx, tx, q, a.Lineage.PreviousNodeRun); err != nil {
		return nil, err
	}
	return &a, nil
}

// A separately accepted submission is an original implementer even while its
// immutable failure Run remains suspended. Only the existing sealed submission
// receipt supplies that proof, and it cannot cross the assignment's Task scope.
func validateWorkspacePredecessor(ctx context.Context, tx *sql.Tx, q ExecutionRequest, run string) error {
	var state string
	err := tx.QueryRowContext(ctx, `SELECT r.state FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 WHERE r.project=? AND r.id=? AND g.goal_id=? AND g.task_id=?`, q.Project, run, q.Goal, q.Task).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrStaleRun
	}
	if err != nil || state == "succeeded" {
		return err
	}
	receipt, err := readExecutionOperationResult(ctx, tx, q.Project, run)
	if err != nil {
		return err
	}
	if receipt.Source.Operation.ID != "seal-submission" || receipt.Result.Outcome != string(DevelopmentSubmitted) {
		return ErrStaleRun
	}
	return nil
}

func authenticateWorkspaceReviewAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, graph ExecutionGraph, binding DevelopmentNodeBinding, m ClaimMaterial, a FixAssignment) error {
	var source NodeID
	var raw, inputs []byte
	if err := tx.QueryRowContext(ctx, `SELECT node_id,result,fixed_inputs FROM flow_runs WHERE project=? AND id=? AND graph_id=? AND state='succeeded'`, q.Project, a.Lineage.SourceRun, q.ExecutionGraph.ID).Scan(&source, &raw, &inputs); err != nil {
		return err
	}
	prior, ok := developmentBinding(graph, source)
	expectedStage := DevelopmentReview
	if a.Gate != nil {
		expectedStage = DevelopmentGate
	}
	if !ok || prior.Stage != expectedStage || prior.BranchID != binding.BranchID || prior.Round+1 != binding.Round || (a.Review == nil && a.Gate == nil) {
		return ErrInvalidResult
	}
	if a.Gate != nil {
		return matchGateFixSource(raw, inputs, m.Inputs["implementation"].Binding, *a.Gate)
	}
	return matchFixSource(raw, inputs, m.Inputs["implementation"].Binding, *a.Review)
}

func workspaceRecoveryResultMatches(c SettleCommand, q ExecutionRequest, project ProjectKey, run string) bool {
	return c.Class == "effect_unknown" && c.EffectState == "unknown" && c.Project == project && c.RunID == run && c.Epoch == q.Epoch && c.ClaimToken == q.ClaimToken && q.Project == project && q.RunID == run
}

func validateWorkspaceRecoveryEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	unknown, err := unresolvedObservedCalls(ctx, tx, q.Project, q.RunID)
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
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	wanted, err := normalizeResourceScope(ExecutionResources{WritePaths: []string{filepath.Dir(path)}, OperationKeys: []string{source.Repository}})
	if err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		current, err := readWorkspaceRecoverySource(ctx, tx, source.Request.Project, source.Request.RunID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, source) {
			return ErrStaleRun
		}
		if err := validateResourceCoverage(source.Request.Resources, wanted); err != nil {
			return err
		}
		held, err := effectiveExecutionHold(ctx, tx, source.Request.Project, source.Request.Goal, source.Request.Task)
		if err != nil {
			return err
		}
		if held {
			return ErrExecutionHeld
		}
		if err := validateOperationRecoveryAdmission(ctx, tx, source.Request); err != nil {
			return err
		}
		if err := requireExecutionStartIntent(ctx, tx, source.Request); err != nil {
			return err
		}
		return validateOperationRecoveryResources(ctx, tx, ExecutionOperationSource{Request: source.Request, Operation: ExecutionOperation{ID: "workspace", Key: source.Repository}})
	})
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
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		return confirmWorkspaceRecovery(ctx, tx, c, wanted, r.store.runtime.policy.Capacity)
	})
}

func confirmWorkspaceRecovery(ctx context.Context, tx *sql.Tx, c WorkspaceRecoveryReceipt, wanted ExecutionResources, capacity int) error {
	q := c.Source.Request
	id := "workspace-recovered-" + q.RunID
	digest := commandDigest("workspace_recovered", c)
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
	if err = requireExecutionStartIntent(ctx, tx, q); err != nil {
		return err
	}
	if err = persistWorkspaceOperationConfirmation(ctx, tx, c); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id='workspace'`, q.Project, q.RunID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM flow_slots WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='quarantined'`, q.Project, q.RunID, c.Source.CurrentEpoch, c.Source.CurrentClaimToken); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_nodes SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, canonicalJSON([]DecisionReason{{Code: "workspace_recovered"}}), q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node); err != nil {
		return err
	}
	if err = persistCommand(ctx, tx, q.Project, id, string(q.Node), q.RunID, digest, c); err != nil {
		return err
	}
	return settleProjections(ctx, tx, q, capacity)
}

func persistWorkspaceOperationConfirmation(ctx context.Context, tx *sql.Tx, c WorkspaceRecoveryReceipt) error {
	q := c.Source.Request
	var receipt []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='workspace'`, q.Project, q.RunID).Scan(&receipt)
	if err == nil {
		if !equalDigest(receipt, c.Digest) {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_execution_operation_confirmations VALUES(?,?,'workspace',?,?)`, q.Project, q.RunID, c.Digest[:], canonicalJSON(q))
	return err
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
	err = tx.QueryRowContext(ctx, `SELECT r.result_identity,c.receipt_digest,o.claim FROM flow_receipts r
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
