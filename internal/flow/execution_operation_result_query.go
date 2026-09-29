package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

func readExecutionOperationResult(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (out ExecutionOperationResultReceipt, err error) {
	var raw, digest []byte
	err = tx.QueryRowContext(ctx, `SELECT result_identity,payload_digest FROM flow_receipts WHERE project=? AND command_id=?`, project, "operation-result-"+run).Scan(&raw, &digest)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil || out.Source.Request.Project != project || out.Source.Request.RunID != run {
		return out, ErrInvalidResult
	}
	if !equalDigest(digest, executionOperationResultDigest(out.Source.Request, out.Source.Operation, out.Receipt, out.Result, out.Assignment)) {
		return out, ErrInvalidResult
	}
	current, err := readExecutionOperationSource(ctx, tx, project, run, out.Source.Operation.ID)
	if err != nil {
		return out, err
	}
	if current.Operation.State != "settled" || !reflect.DeepEqual(current.Request, out.Source.Request) || current.ResultDigest != out.Source.ResultDigest || !bytes.Equal(current.Result, out.Source.Result) {
		return out, ErrInvalidResult
	}
	var receipt []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id=?`, project, run, out.Source.Operation.ID).Scan(&receipt)
	if err == nil && !equalDigest(receipt, out.Receipt) {
		err = ErrInvalidResult
	}
	return out, err
}

func loadOperationConfirmedOutputs(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, node *WorkSnapshot) (bool, error) {
	receipt, err := readExecutionOperationResult(ctx, tx, project, run)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	node.Outcome = receipt.Result.Outcome
	node.Outputs, err = readRunArtifacts(ctx, tx, project, run)
	if err == nil && !reflect.DeepEqual(node.Outputs, receipt.Settlement.Artifacts) {
		return false, ErrInvalidResult
	}
	return err == nil, err
}

func operationResultEffectsConfirmed(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, digest []byte) (bool, error) {
	receipt, err := readExecutionOperationResult(ctx, tx, project, run)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return equalDigest(digest, receipt.Source.ResultDigest), nil
}

// Producer validation still authenticates the current accepted WorkUnit, graph,
// round and exact fixed inputs. This supplies its independently accepted result
// without treating the original stopped Run as an executor success.
func operationProducerResult(ctx context.Context, tx *sql.Tx, project ProjectKey, run, state string, raw []byte) ([]byte, bool, error) {
	if state == "succeeded" {
		return raw, true, nil
	}
	receipt, err := readExecutionOperationResult(ctx, tx, project, run)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return canonicalJSON(receipt.Result), true, nil
}

func readRecoveredGateReport(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, out *RunDetail) error {
	receipt, err := readExecutionOperationResult(ctx, tx, project, run)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	out.GateReport = parkedGateReport(out.Stage, receipt.Result)
	return nil
}
