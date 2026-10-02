package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

// Interpret separately accepted owner evidence without changing the original
// unknown result. A Gate receipt covers only its exact stopped source and never
// overrides a sibling operation or unresolved model invocation.
func executionRecoveryConfirmed(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, digest []byte) (bool, error) {
	confirmed, err := workspaceRecoveryConfirmed(ctx, tx, project, run, digest)
	if err != nil || confirmed {
		return confirmed, err
	}
	confirmed, err = operationResultEffectsConfirmed(ctx, tx, project, run, digest)
	if err != nil || confirmed {
		return confirmed, err
	}
	confirmed, err = gateOperationRecoveryConfirmed(ctx, tx, project, run, digest)
	if err != nil || confirmed {
		return confirmed, err
	}
	return submissionRecoveryConfirmed(ctx, tx, project, run, digest)
}

func gateOperationRecoveryConfirmed(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, digest []byte) (bool, error) {
	var raw, receipt []byte
	err := tx.QueryRowContext(ctx, `SELECT current_claim,receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='gate'`, project, run).Scan(&raw, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var c ConfirmExecutionOperationCommand
	if json.Unmarshal(raw, &c) != nil || c.Source == nil {
		return false, nil
	}
	source, err := readExecutionOperationSource(ctx, tx, project, run, "gate")
	if err != nil {
		return false, err
	}
	if !matchesGateOperationConfirmation(c, source, digest, receipt) {
		return false, nil
	}
	err = ownerGateEffectsSettled(ctx, tx, source.Request)
	if errors.Is(err, ErrIntegrationReconciliationRequired) {
		return false, nil
	}
	return err == nil, err
}

func matchesGateOperationConfirmation(c ConfirmExecutionOperationCommand, source ExecutionOperationSource, digest, receipt []byte) bool {
	if c.Project != source.Request.Project || c.RunID != source.Request.RunID || c.Operation.ID != "gate" || c.Operation.Key != source.Operation.Key || c.Receipt == [32]byte{} || !equalDigest(receipt, c.Receipt) {
		return false
	}
	if source.Stage != DevelopmentGate || source.Operation.State != "settled" || source.RunState != "suspended" || c.Source.RunState != source.RunState {
		return false
	}
	return equalDigest(digest, source.ResultDigest) && c.Source.ResultDigest == source.ResultDigest && bytes.Equal(c.Source.Result, source.Result) && reflect.DeepEqual(c.Source.Request, source.Request)
}

func validateRecoveredGateRepair(source ExecutionOperationSource, receipt [32]byte, result SettleCommand) error {
	report := parkedGateReport(source.Stage, result)
	if report == nil || report.Binding.Gate.Digest != receipt || result.Reason != "gate_repair_required" || result.RemainingWork != GateRepairRequired || result.Outcome != "" {
		return ErrInvalidResult
	}
	return validateSettlement(result, source.Material.WorkUnit)
}

// Recovered business evidence follows the same correction planner as a normally
// delivered Gate result. Only the planner's source observation is projected as
// running; the stopped Run and its original result remain immutable.
func planRecoveredGateViolation(ctx context.Context, tx *sql.Tx, q ExecutionRequest, result SettleCommand, assignment WorkID) (*GoalBundle, *DevelopmentExpansionApplication, error) {
	if result.Outcome != string(DevelopmentGateViolation) {
		return nil, nil, nil
	}
	bundle, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return nil, nil, err
	}
	for i := range snapshot.Units {
		if snapshot.Units[i].ID == q.WorkUnit {
			snapshot.Units[i].State = WorkRunning
		}
	}
	plan, err := PlanDevelopmentExpansion(DevelopmentExpansionRequest{Workflow: snapshot, Source: q.WorkUnit, Result: result})
	if err != nil {
		return nil, nil, fmt.Errorf("plan recovered Gate correction: %w", err)
	}
	if err := validateDevelopmentReplacementBindings(graph, plan); err != nil {
		return nil, nil, err
	}
	application, err := DevelopmentWorkflowApplication(graph, q.WorkUnit, plan, assignment)
	if err != nil {
		return nil, nil, fmt.Errorf("bind recovered Gate correction: %w", err)
	}
	next, err := buildDevelopmentRevision(bundle, graph, q.Task, application, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("build recovered Gate correction: %w", err)
	}
	return &next, &application, err
}
