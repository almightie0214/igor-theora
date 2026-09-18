package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	return gateOperationRecoveryConfirmed(ctx, tx, project, run, digest)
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
