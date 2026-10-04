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
	Request      ExecutionRequest
	Operation    ExecutionOperation
	Material     ClaimMaterial
	Stage        DevelopmentStage
	RunState     string
	Result       []byte
	ResultDigest [32]byte
	OriginClaim  []byte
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
	err = tx.QueryRowContext(ctx, `SELECT o.claim,o.effect_key,o.state,r.state,r.result,r.result_digest
 FROM flow_execution_operations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id
 WHERE o.project=? AND o.run_id=? AND o.operation_id=?`, project, run, id).Scan(&claim, &out.Operation.Key, &out.Operation.State, &out.RunState, &out.Result, &digest)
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
	out.OriginClaim = bytes.Clone(claim)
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
// authenticated from original receipt bytes, never a successor's authority.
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
		var receipt struct{ Request json.RawMessage }
		if json.Unmarshal(raw, &receipt) == nil && len(receipt.Request) != 0 && bytes.Equal(receipt.Request, claim) {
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
// effect. Only actual live writers prevent a conflicting effect.
func (r Root) ValidateExecutionOperationRecovery(ctx context.Context, source ExecutionOperationSource, resources ExecutionResources) error {
	return r.executionOperationRecovery(ctx, source, resources, false)
}

// BeginExecutionOperationRecovery holds the original physical key until the
// trusted executor joins and reports EndExecutionOperationRecovery. It does not replay
// a recorded command or change the original uncertain outcome.
func (r Root) BeginExecutionOperationRecovery(ctx context.Context, source ExecutionOperationSource, resources ExecutionResources) error {
	return r.executionOperationRecovery(ctx, source, resources, true)
}

// EndExecutionOperationRecovery is called only after the native recovery body
// and its children joined. It removes physical occupancy without rewriting the
// original operation's uncertain state or any owner receipt.
func (r Root) EndExecutionOperationRecovery(ctx context.Context, source ExecutionOperationSource) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	q := source.Request
	if err := r.store.write(ctx, func(tx *sql.Tx) error {
		current, err := readExecutionOperationSource(ctx, tx, q.Project, q.RunID, source.Operation.ID)
		if err != nil {
			return err
		}
		if !bytes.Equal(current.OriginClaim, source.OriginClaim) || current.Operation.Key != source.Operation.Key {
			return ErrStaleRun
		}
		return nil
	}); err != nil {
		return err
	}
	r.store.writer.Lock()
	identity := executionOperationIdentity{q.Project, q.RunID, source.Operation.ID}
	if r.store.runtime.liveOperations[identity].recovering {
		delete(r.store.runtime.liveOperations, identity)
	}
	r.store.writer.Unlock()
	return nil
}
func (r Root) executionOperationRecovery(ctx context.Context, source ExecutionOperationSource, resources ExecutionResources, begin bool) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	wanted, err := normalizeResourceScope(resources)
	if err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		current, err := readExecutionOperationSource(ctx, tx, source.Request.Project, source.Request.RunID, source.Operation.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, source) {
			return ErrStaleRun
		}
		if !r.store.runtime.initialized {
			return ErrStaleRun
		}
		if begin && runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: source.Request.Project, RunID: source.Request.RunID}) {
			return ErrOperationOwnerActive
		}
		return r.store.validateExecutionOperationRecovery(ctx, tx, source, wanted)
	})
	if err != nil || !begin {
		return err
	}
	r.store.writer.Lock()
	q := source.Request
	r.store.runtime.liveOperations[executionOperationIdentity{q.Project, q.RunID, source.Operation.ID}] = executionOperationLifetime{ExecutionOperation: source.Operation, recovering: true}
	r.store.writer.Unlock()
	return nil
}

func (s *store) validateExecutionOperationRecovery(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource, wanted ExecutionResources) error {
	q := source.Request
	if _, live := s.runtime.liveExecutions[ExecutionClaim{Project: q.Project, RunID: q.RunID}]; live {
		return ErrOperationOwnerActive
	}
	if source.Operation.State != "active" && source.Operation.State != "unknown" {
		return ErrOperationReplayed
	}
	var err error
	q, err = readOperationRecoveryClaim(ctx, tx, q)
	if err != nil {
		return err
	}
	if err := requireOperationOwnerEnded(ctx, tx, q.Project, q.RunID); err != nil {
		return err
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
	return s.validateOperationRecoveryResources(source)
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
func operationResultMayAdvance(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource, result SettleCommand) (bool, error) {
	var current bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_current_workflows WHERE project=? AND workflow_id=?)`, source.Request.Project, source.Request.WorkflowRun).Scan(&current)
	if err != nil || !current {
		return false, err
	}
	if source.RunState == "observed" {
		// A durable owner receipt can arrive before the original unknown result is accepted.
		// Confirm that effect now; never replace the immutable pending observation.
		if source.ResultDigest != commandDigest("result", canonicalResult(result)) {
			return false, nil
		}
		if err := validateOperationRecoveryNode(ctx, tx, source.Request); err != nil {
			return false, nil
		}
		return true, nil
	}
	if source.RunState != "suspended" {
		return false, nil
	}
	if err := validateOperationRecoveryNode(ctx, tx, source.Request); err != nil {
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
		if state.State != WorkRunning && state.State != WorkParked && state.State != WorkPending {
			return ErrResumeDenied
		}
		var current string
		if err := tx.QueryRowContext(ctx, `SELECT current_execution FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&current); err != nil {
			return err
		}
		if current != q.RunID {
			return ErrStaleRun
		}
		if binding, ok := developmentBinding(task.Workflow, q.WorkUnit); ok && binding.Retired {
			return ErrResumeDenied
		}
		return nil
	}
	return ErrStaleRun
}

func (s *store) validateOperationRecoveryResources(source ExecutionOperationSource) error {
	q := source.Request
	held := ExecutionResources{WritePaths: q.Resources.WritePaths, EffectKeys: append(slices.Clone(q.Resources.EffectKeys), source.Operation.Key)}
	for owner, resources := range s.runtime.liveExecutions {
		if owner.Project == q.Project && owner.RunID == q.RunID {
			continue
		}
		resources.OperationKeys = nil
		if resourceScopesConflict(held, resources) {
			return ErrOperationContended
		}
	}
	for owner, operation := range s.runtime.liveOperations {
		if owner.Project == q.Project && owner.RunID == q.RunID && owner.OperationID == source.Operation.ID {
			continue
		}
		if resourceScopesConflict(held, ExecutionResources{EffectKeys: []string{operation.Key}}) {
			return ErrOperationContended
		}
	}
	return nil
}
