package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// ExecutionOperationSource is trusted owner evidence. Request is the immutable
// operation origin, not the current Run claim. Reading it grants no authority.
type ExecutionOperationSource struct {
	Request           ExecutionRequest
	Operation         ExecutionOperation
	Material          ClaimMaterial
	Stage             DevelopmentStage
	RunState          string
	Result            []byte
	ResultDigest      [32]byte
	CurrentEpoch      int64
	CurrentClaimToken string
	RuntimeEpoch      int64
}

func (r Root) ReadExecutionOperationSource(ctx context.Context, project ProjectKey, run, id string) (out ExecutionOperationSource, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readExecutionOperationSource(ctx, tx, project, run, id)
		return e
	})
	return out, err
}

func readExecutionOperationSource(ctx context.Context, tx *sql.Tx, project ProjectKey, run, id string) (out ExecutionOperationSource, err error) {
	var claim, digest []byte
	out.Operation.ID = id
	err = tx.QueryRowContext(ctx, `SELECT o.claim,o.effect_key,o.state,r.state,r.result,r.result_digest,r.epoch,r.claim_token,(SELECT max(epoch) FROM flow_epochs)
 FROM flow_execution_operations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id
 WHERE o.project=? AND o.run_id=? AND o.operation_id=?`, project, run, id).Scan(&claim, &out.Operation.Key, &out.Operation.State, &out.RunState, &out.Result, &digest, &out.CurrentEpoch, &out.CurrentClaimToken, &out.RuntimeEpoch)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(claim, &out.Request) != nil || out.Request.Project != project || out.Request.RunID != run {
		return out, ErrStaleRun
	}
	if len(digest) != 0 && len(digest) != len(out.ResultDigest) {
		return out, ErrInvalidResult
	}
	copy(out.ResultDigest[:], digest)
	if err = authenticateOperationOrigin(ctx, tx, out.Request, claim); err != nil {
		return out, err
	}
	if err = validateResourceCoverage(out.Request.Resources, ExecutionResources{OperationKeys: []string{out.Operation.Key}}); err != nil {
		return out, err
	}
	out.Material, err = readClaimDefinition(ctx, tx, out.Request)
	if err != nil {
		return out, err
	}
	out.Material, err = readClaimInputs(ctx, tx, out.Request, out.Material)
	out.Stage = out.Material.Work.Stage
	return out, err
}

// A retained operation claim must match an actual Flow claim receipt. It is
// never authenticated using the current token, which may belong to a successor.
func authenticateOperationOrigin(ctx context.Context, tx *sql.Tx, q ExecutionRequest, claim []byte) error {
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND command_id IS NOT NULL`, q.Project, q.RunID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var receipt ClaimReceipt
		if json.Unmarshal(raw, &receipt) == nil && receipt.Request != nil && bytes.Equal(canonicalJSON(*receipt.Request), claim) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ErrStaleRun
}

// ValidateExecutionOperationRecovery is the callback immediately before a new
// Studio effect and receipt seal. No transaction extends over that external
// effect. The unsettled operation and retained resources prevent a new claimant.
func (r Root) ValidateExecutionOperationRecovery(ctx context.Context, source ExecutionOperationSource, resources ExecutionResources) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	wanted, err := normalizeResourceScope(resources)
	if err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		current, err := readExecutionOperationSource(ctx, tx, source.Request.Project, source.Request.RunID, source.Operation.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, source) {
			return ErrStaleRun
		}
		if r.store.runtime.epoch == 0 || r.store.runtime.epoch != source.RuntimeEpoch {
			return ErrStaleRun
		}
		return validateExecutionOperationRecovery(ctx, tx, source, wanted)
	})
}

func validateExecutionOperationRecovery(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource, wanted ExecutionResources) error {
	q := source.Request
	if source.Operation.State != "active" && source.Operation.State != "unknown" {
		return ErrOperationReplayed
	}
	var err error
	q, err = readOperationRecoveryClaim(ctx, tx, q, source.CurrentEpoch, source.CurrentClaimToken)
	if err != nil {
		return err
	}
	if source.RunState != "suspended" && (source.RunState != "running" || q.Epoch >= source.RuntimeEpoch) {
		return ErrOperationOwnerActive
	}
	if err := validateGateStoppedResources(ctx, tx, q, q.Resources); err != nil {
		return err
	}
	if err := validateResourceCoverage(q.Resources, wanted); err != nil {
		return err
	}
	held, err := effectiveExecutionHold(ctx, tx, q.Project, q.Goal, q.Task)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	if err := validateOperationRecoveryAdmission(ctx, tx, q); err != nil {
		return err
	}
	if err := requireExecutionStartIntent(ctx, tx, q); err != nil {
		return err
	}
	return validateOperationRecoveryResources(ctx, tx, source)
}

func validateOperationRecoveryAdmission(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	reason, err := executionPauseAdmission(ctx, tx, q.Project)
	if err != nil {
		return err
	}
	if reason != "" {
		return ErrExecutionResumeBlocked
	}
	scope, reason, err := scopeClaimAdmission(ctx, tx, q.Project)
	if err != nil {
		return err
	}
	if reason != "" || !slices.Contains(scope.Members, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
		return ErrExecutionResumeBlocked
	}
	return validateOperationRecoveryNode(ctx, tx, q)
}

// Completed evidence may be confirmed automatically, but a cancelled Run may
// not unlock downstream work until the operator requests this stopped Task.
func operationResultMayAdvance(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource) (bool, error) {
	var current bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_current_workflows WHERE project=? AND workflow_id=?)`, source.Request.Project, source.Request.WorkflowRun).Scan(&current)
	if err != nil || !current {
		return false, err
	}
	if source.RunState == "observed" {
		return true, nil
	}
	if source.RunState != "suspended" {
		return false, nil
	}
	err = requireExecutionStartIntent(ctx, tx, source.Request)
	if errors.Is(err, ErrResumeDenied) {
		return false, nil
	}
	return err == nil, err
}

func validateOperationRecoveryNode(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
	if err != nil {
		return err
	}
	for _, task := range snapshot.Bundle.Tasks {
		if task.ID != q.Task || task.Workflow.WorkflowRun != q.WorkflowRun {
			continue
		}
		state := snapshot.Units[q.WorkUnit]
		if state.State != WorkRunning && state.State != WorkParked {
			return ErrResumeDenied
		}
		if state.State == WorkRunning && state.ActiveRun != q.RunID {
			return ErrStaleRun
		}
		if state.State == WorkParked && state.retryRun != q.RunID {
			return ErrStaleRun
		}
		if binding, ok := developmentBinding(task.Workflow, q.WorkUnit); ok && binding.Retired {
			return ErrResumeDenied
		}
		return nil
	}
	return ErrStaleRun
}

func validateOperationRecoveryResources(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource) error {
	q := source.Request
	rows, err := tx.QueryContext(ctx, `SELECT resources FROM flow_execution_resources WHERE project!=? OR run_id!=?
 UNION ALL SELECT resources FROM flow_development_handoffs WHERE claimed_run IS NULL
 UNION ALL SELECT json_object('EffectKeys',json_array(effect_key)) FROM flow_execution_operations o
 WHERE `+executionOperationLocalHold+` AND (project!=? OR run_id!=? OR operation_id!=?)`, q.Project, q.RunID, q.Project, q.RunID, source.Operation.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	// Only this operation's key is active; other OperationKeys remain dormant.
	held := ExecutionResources{WritePaths: q.Resources.WritePaths, EffectKeys: append(slices.Clone(q.Resources.EffectKeys), source.Operation.Key)}
	for rows.Next() {
		var raw []byte
		var other ExecutionResources
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &other); err != nil {
			return err
		}
		other.OperationKeys = nil
		if resourceScopesConflict(held, other) {
			return ErrOperationProtected
		}
	}
	return rows.Err()
}
