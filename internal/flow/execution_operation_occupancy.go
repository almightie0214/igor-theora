package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// A late owner confirmation may finish occupancy that an already sealed
// observation quarantined. It grants no business acceptance to a retired Run.
func settleRetiredObservedExecution(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	current, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if err != nil || current.ID == q.WorkflowRun {
		return err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT result FROM flow_execution_observations WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var result SettleCommand
	if err = json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if result.EffectState != "settled" {
		return nil
	}
	var observed ExecutionObservationReceipt
	found, err := loadExecutionObservation(ctx, tx, result, commandDigest("result", canonicalResult(result)), &observed)
	if err != nil || !found {
		return errors.Join(ErrInvalidResult, err)
	}
	if err = ownerGateEffectsSettled(ctx, tx, q); errors.Is(err, ErrIntegrationReconciliationRequired) {
		return nil
	}
	if err != nil {
		return err
	}
	c := TaskCompletionRecoveryCommand{Project: q.Project, SourceRun: q.RunID}
	if err = releaseStoppedProcessOccupancy(ctx, tx, c, result.Epoch, result.ClaimToken); err != nil {
		return err
	}
	return settleRetiredIntegrationReservations(ctx, tx, q.Project, q.Task)
}
