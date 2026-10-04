package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
)

// ExecutionOperationResultReceipt binds an accepted Studio result separately
// from the original stopped Run. It uses existing command/operation receipts;
// the original result and original producer Run remain immutable.
type ExecutionOperationResultReceipt struct {
	Source     ExecutionOperationSource
	Receipt    [32]byte
	Result     SettleCommand
	Assignment WorkID
	Settlement SettleReceipt
}

// AcceptExecutionOperationResult consumes only owner-verified normalized
// deterministic results. A running crash only confirms its effect; ordinary
// Claim creates a distinct execution. A stopped owner can advance its current
// WorkUnit from a durable receipt without another execution or another Artifact.
func (r Root) AcceptExecutionOperationResult(ctx context.Context, source ExecutionOperationSource, receipt [32]byte, result SettleCommand, assignment WorkID) (out SettleReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateResultUTF8(result); err != nil {
		return out, err
	}
	q := source.Request
	id := "operation-result-" + q.RunID
	digest := executionOperationResultDigest(source.Request, source.Operation, receipt, result, assignment)
	var dispatches []ExecutionDispatch
	r.store.admission.Lock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior ExecutionOperationResultReceipt
		found, err := loadCommandReceipt(ctx, tx, q.Project, id, digest, &prior)
		if err != nil || found {
			out = prior.Settlement
			return err
		}
		var confirmed ExecutionOperationConfirmation
		found, err = loadCommandReceipt(ctx, tx, q.Project, "operation-effect-"+q.RunID, digest, &confirmed)
		if err != nil {
			return err
		}
		if found {
			advance, err := operationResultMayAdvance(ctx, tx, source, result)
			if err != nil || !advance {
				out = SettleReceipt{RunID: q.RunID, ResultID: result.ResultID, Artifacts: make(map[string]ArtifactBinding)}
				return err
			}
		}
		current, err := readExecutionOperationSource(ctx, tx, q.Project, q.RunID, source.Operation.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, source) {
			return ErrStaleRun
		}
		if err := validateExecutionOperationResult(current, receipt, result); err != nil {
			return err
		}
		command := ConfirmExecutionOperationCommand{Project: q.Project, RunID: q.RunID, CommandID: id, Operation: source.Operation, Receipt: receipt, Source: &source}
		if err := confirmExecutionOperation(ctx, tx, command); err != nil {
			return err
		}
		out = SettleReceipt{RunID: q.RunID, ResultID: result.ResultID, Artifacts: make(map[string]ArtifactBinding)}
		advance, err := operationResultMayAdvance(ctx, tx, source, result)
		if err != nil {
			return err
		}
		if !advance {
			confirmed = ExecutionOperationConfirmation{Operation: source.Operation, Receipt: receipt}
			confirmed.Operation.State = "settled"
			return persistCommand(ctx, tx, q.Project, "operation-effect-"+q.RunID, string(q.WorkUnit), q.RunID, digest, confirmed)
		}
		if source.RunState == "observed" {
			out, err = r.acceptObservedOperationResult(ctx, tx, result, assignment)
			return err
		}
		return acceptStoppedOperationResult(ctx, tx, &r.store.runtime, source, receipt, result, assignment, digest, &out, &dispatches)
	})
	r.store.admission.Unlock()
	if err == nil && len(dispatches) != 0 {
		r.notifyExecutionStop(ExecutionStopEvent{Dispatches: dispatches})
	}
	return out, err
}

// Observation committed before business acceptance is the normal immutable
// result path, not a fabricated suspended-owner recovery result.
func (r Root) acceptObservedOperationResult(ctx context.Context, tx *sql.Tx, result SettleCommand, assignment WorkID) (SettleReceipt, error) {
	digest := commandDigest("result", canonicalResult(result))
	var observed ExecutionObservationReceipt
	found, err := loadExecutionObservation(ctx, tx, result, digest, &observed)
	if err != nil {
		return SettleReceipt{}, err
	}
	if !found {
		return SettleReceipt{}, ErrStaleRun
	}
	if err = validateExecutionObservationEvidence(ctx, tx, observed, result.Calls); err != nil {
		return SettleReceipt{}, err
	}
	plan, err := r.planAcceptedDevelopmentWithAssignment(ctx, tx, result, assignment)
	if err != nil {
		return SettleReceipt{}, err
	}
	out, _, err := r.store.settleFreshResult(ctx, tx, result, plan, digest)
	return out, err
}

func executionOperationResultDigest(q ExecutionRequest, operation ExecutionOperation, receipt [32]byte, result SettleCommand, assignment WorkID) [32]byte {
	operation.State = ""
	return commandDigest("execution_operation_result", struct {
		Request    ExecutionRequest
		Operation  ExecutionOperation
		Receipt    [32]byte
		Result     SettleCommand
		Assignment WorkID
	}{q, operation, receipt, canonicalResult(result), assignment})
}

func validateExecutionOperationResult(source ExecutionOperationSource, receipt [32]byte, result SettleCommand) error {
	q := source.Request
	if receipt == [32]byte{} || result.Project != q.Project || result.RunID != q.RunID {
		return ErrInvalidResult
	}
	if !executionOperationProducesResult(source.Operation.ID, source.Stage) {
		return ErrDevelopmentContract
	}
	if err := validateResultIdentity(result); err != nil {
		return err
	}
	if result.EffectState != "settled" {
		return ErrInvalidResult
	}
	if result.Class == "parked" {
		return validateRecoveredGateRepair(source, receipt, result)
	}
	if result.Class != "success" {
		return ErrInvalidResult
	}
	if err := validateSettlement(result, source.Material.WorkUnit); err != nil {
		return err
	}
	if err := validateOperationResultSources(q, result); err != nil {
		return err
	}
	_, err := DecideDevelopmentResult(source.Stage, result)
	return err
}

func validateOperationResultSources(q ExecutionRequest, result SettleCommand) error {
	expected := make([]string, 0, len(q.Inputs))
	for _, input := range q.Inputs {
		expected = append(expected, input.ID)
	}
	slices.Sort(expected)
	expected = slices.Compact(expected)
	for _, output := range result.Outputs {
		actual := slices.Clone(output.Sources)
		slices.Sort(actual)
		if !slices.Equal(actual, expected) {
			return ErrInvalidResult
		}
	}
	return nil
}

func executionOperationProducesResult(id string, stage DevelopmentStage) bool {
	switch id {
	case "finalize":
		return stage == DevelopmentFinalize
	case "prepare":
		return stage == DevelopmentPrepare
	case "gate":
		return stage == DevelopmentGate
	case "seal-submission":
		return stage == DevelopmentImplement || stage == DevelopmentFix
	default:
		return false
	}
}

func acceptStoppedOperationResult(ctx context.Context, tx *sql.Tx, rt *runtimeState, source ExecutionOperationSource, receipt [32]byte, result SettleCommand, assignment WorkID, digest [32]byte, out *SettleReceipt, dispatches *[]ExecutionDispatch) error {
	q := source.Request
	current, err := validateStoppedOperationResult(ctx, tx, source)
	if err != nil {
		return err
	}
	next, application, err := planRecoveredGateViolation(ctx, tx, current, result, assignment)
	if err != nil {
		return err
	}
	conflict, err := prepareIntegrationConflict(ctx, tx, q, result)
	if err != nil {
		return err
	}
	if err = persistSettlementArtifacts(ctx, tx, q, result, out); err != nil {
		return err
	}
	if err = persistOperationResultProjection(ctx, tx, current, result, conflict != nil); err != nil {
		return err
	}
	if err = persistSettlementExpansion(ctx, tx, rt, current, result, next, application, out); err != nil {
		return err
	}
	accepted := ExecutionOperationResultReceipt{Source: source, Receipt: receipt, Result: canonicalResult(result), Assignment: assignment, Settlement: *out}
	if err = persistCommand(ctx, tx, q.Project, "operation-result-"+q.RunID, string(q.WorkUnit), q.RunID, digest, accepted); err != nil {
		return err
	}
	if err = persistOperationResultDecision(ctx, tx, rt, source, result, conflict); err != nil {
		return err
	}
	if result.Class == "success" {
		var stopped []ExecutionDispatch
		stopped, err = retireResolvedOperationInvestigations(ctx, tx, source)
		if err != nil {
			return err
		}
		*dispatches = append(*dispatches, stopped...)
	}
	return settleProjections(ctx, tx, current)
}

func validateStoppedOperationResult(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource) (ExecutionRequest, error) {
	q := source.Request
	var original SettleCommand
	if source.RunState != "suspended" || json.Unmarshal(source.Result, &original) != nil {
		return q, ErrStaleRun
	}
	q, err := readOperationRecoveryClaim(ctx, tx, q)
	if err != nil {
		return q, err
	}
	if original.Project != q.Project || original.RunID != q.RunID {
		return q, ErrStaleRun
	}
	if original.Class != "effect_unknown" || original.EffectState != "unknown" || original.Stop != nil || source.ResultDigest == [32]byte{} {
		return q, ErrResumeDenied
	}
	if err := validateOperationRecoveryNode(ctx, tx, q); err != nil {
		return q, err
	}
	if err := validateGateStoppedResources(ctx, tx, q, q.Resources); err != nil {
		return q, err
	}
	return q, ownerGateEffectsSettled(ctx, tx, q)
}

func persistOperationResultProjection(ctx context.Context, tx *sql.Tx, q ExecutionRequest, result SettleCommand, conflict bool) error {
	if err := releaseDevelopmentHandoff(ctx, tx, q); err != nil {
		return err
	}
	if !conflict {
		state, reason := "succeeded", "owner_result_confirmed"
		if result.Class == "parked" {
			state, reason = "parked", result.Reason
		}
		if _, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state=?,accepted_run_id=?,reason=? WHERE project=? AND workflow_id=?  AND id=? AND state='parked'`, state, q.RunID, canonicalJSON([]DecisionReason{{Code: reason}}), q.Project, q.WorkflowRun, q.WorkUnit); err != nil {
			return err
		}
		if result.Class == "success" {
			if err := persistWorkUnitCompletion(ctx, tx, result, q); err != nil {
				return err
			}
		}
	}
	return nil
}

func persistOperationResultDecision(ctx context.Context, tx *sql.Tx, rt *runtimeState, source ExecutionOperationSource, result SettleCommand, conflict *IntegrationConflictNotification) error {
	if conflict == nil {
		return nil
	}
	q := source.Request
	decision, err := DecideDevelopmentResult(source.Stage, result)
	if err != nil {
		return err
	}
	graph, err := loadHandoffGraph(ctx, tx, q)
	if err != nil {
		return err
	}
	if err := retireDevelopmentNodes(ctx, tx, q.Project, graph, DevelopmentExpansionPlan{Source: q.WorkUnit, TaskState: decision.TaskState, ParkReason: decision.ParkReason}); err != nil {
		return err
	}
	if err := persistIntegrationConflict(ctx, tx, conflict, nil); err != nil {
		return err
	}
	return persistRecoveredConflictInvestigation(ctx, tx, rt, source, result, conflict)
}
