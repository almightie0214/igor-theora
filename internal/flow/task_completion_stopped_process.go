package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// StoppedProcessContinuationEvidence binds context consumption to original
// physical receipts. It never certifies effect success or fresh eligibility.
type StoppedProcessContinuationEvidence struct {
	SourceRun    string
	ResultDigest [32]byte
	Operations   []StoppedProcessOperation
}
type StoppedProcessOperation struct {
	OperationID, Key string
	Receipt          [32]byte
}

// GuardTaskCompletionRecovery serializes the current Start authority with
// Studio's own owner/cursor transaction. No Flow transaction spans that write.
func (r Root) GuardTaskCompletionRecovery(ctx context.Context, c TaskCompletionRecoveryCommand, proof StoppedProcessContinuationEvidence, apply func() error) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if apply == nil {
		return ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	validate := func() error {
		return r.store.write(ctx, func(tx *sql.Tx) error {
			if r.store.runtime.epoch == 0 {
				return ErrRuntimeUnavailable
			}
			q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkUnit: c.SourceWork, RunID: c.SourceRun}
			b, g, err := loadTaskRecoverySnapshot(ctx, tx, q)
			if err != nil {
				return err
			}
			if _, err = validateTaskCompletionRecoverySource(ctx, tx, c, b, g); err != nil {
				return err
			}
			var state, progress string
			if err := tx.QueryRowContext(ctx, `SELECT r.state,w.state FROM flow_execution_records r JOIN flow_work_records w ON w.project=r.project AND w.workflow_id=r.workflow_id AND w.id=r.work_unit WHERE r.project=? AND r.id=?`, c.Project, c.SourceRun).Scan(&state, &progress); err != nil {
				return err
			}
			if state != "suspended" || progress != "parked" {
				return ErrResumeDenied
			}
			return validateStoppedProcessEvidence(ctx, tx, c.Project, proof, c.SourceRun, c.ResultDigest)
		})
	}
	if err := validate(); err != nil {
		return err
	}
	if err := apply(); err != nil {
		return err
	}
	return validate()
}

func validateStoppedProcessEvidence(ctx context.Context, tx *sql.Tx, project ProjectKey, proof StoppedProcessContinuationEvidence, run string, result [32]byte) error {
	if proof.SourceRun != run || proof.ResultDigest != result || result == ([32]byte{}) || len(proof.Operations) == 0 {
		return ErrStaleRun
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, project, run).Scan(&count); err != nil {
		return err
	}
	if count != len(proof.Operations) {
		return ErrIntegrationReconciliationRequired
	}
	seen := map[string]bool{}
	for _, op := range proof.Operations {
		if seen[op.OperationID] || !strings.HasPrefix(op.OperationID, "process-") || op.Receipt == ([32]byte{}) {
			return ErrInvalidResult
		}
		seen[op.OperationID] = true
		if err := validateStoppedProcessRelease(ctx, tx, project, run, op); err != nil {
			return err
		}
	}
	return nil
}

func validateStoppedProcessRelease(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, op StoppedProcessOperation) error {
	var state, key, releasedKey string
	var claim, releasedClaim, receipt []byte
	err := tx.QueryRowContext(ctx, `SELECT o.state,o.effect_key,o.claim,r.effect_key,r.claim,r.receipt_digest FROM flow_execution_operations o JOIN flow_execution_operation_releases r ON r.project=o.project AND r.run_id=o.run_id AND r.operation_id=o.operation_id WHERE o.project=? AND o.run_id=? AND o.operation_id=?`, project, run, op.OperationID).Scan(&state, &key, &claim, &releasedKey, &releasedClaim, &receipt)
	if err != nil {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	if state != "unknown" || key != op.Key || releasedKey != key || !bytes.Equal(claim, releasedClaim) || !equalDigest(receipt, op.Receipt) {
		return ErrStaleRun
	}
	var q ExecutionRequest
	if json.Unmarshal(claim, &q) != nil || q.Project != project || q.RunID != run {
		return ErrInvalidResult
	}
	return authenticateOperationOrigin(ctx, tx, q, claim)
}

func stoppedTaskCompletionResume(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest) (ResumeReceipt, bool, error) {
	proof := c.OwnerEvidence.StoppedProcess
	out := ResumeReceipt{Resumed: true, RunID: c.SourceRun, StoppedProcess: proof}
	if c.OwnerEvidence.FreshEligible || !c.OwnerEvidence.ContinuationReady {
		return out, false, ErrExecutionResumeBlocked
	}
	if err := validateStoppedProcessEvidence(ctx, tx, c.Project, *proof, c.SourceRun, c.ResultDigest); err != nil {
		return out, false, err
	}
	var raw []byte
	var state, claim string
	var epoch int64
	// Authenticate release against the proved original writer, not the current
	// occupancy fields projected into flow_execution_records after takeover.
	err := tx.QueryRowContext(ctx, `SELECT r.state,r.result,json_extract(o.claim,'$.Epoch'),json_extract(o.claim,'$.ClaimToken') FROM flow_execution_records r JOIN flow_execution_operations o ON o.project=r.project AND o.run_id=r.id WHERE r.project=? AND r.id=? AND o.operation_id=?`, c.Project, c.SourceRun, proof.Operations[0].OperationID).Scan(&state, &raw, &epoch, &claim)
	if err != nil {
		return out, false, err
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil {
		return out, false, ErrInvalidResult
	}
	// Studio proves execution/history readiness; Flow retains its handoff,
	// prerequisite and budget obligations without supplying a new budget grant.
	if state != "suspended" || len(result.Checkpoint) == 0 || result.Prerequisite != nil || result.Class == "budget_exhausted" {
		return out, false, ErrResumeDenied
	}
	if err = rejectIntegrationCheckpointResume(ctx, tx, q, result); err != nil {
		return out, false, err
	}
	// Exact ended writers no longer occupy the Work slot. Their unknown operations
	// remain immutable and still protect subsequent same-key process/Gate calls.
	err = releaseStoppedProcessOccupancy(ctx, tx, c, epoch, claim)
	return out, false, err
}

func releaseStoppedProcessOccupancy(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, epoch int64, claim string) error {
	var retained int
	err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?)+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, c.Project, c.SourceRun, c.Project, c.SourceRun).Scan(&retained)
	if err != nil || retained == 0 {
		return err
	}
	return releaseTaskCompletionOccupancy(ctx, tx, c, epoch, claim)
}

func loadStoppedProcessContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest, run string, result SettleCommand) (bool, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Resumed')=1 ORDER BY sequence DESC LIMIT 1`, q.Project, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var receipt ResumeReceipt
	if json.Unmarshal(raw, &receipt) != nil {
		return false, ErrInvalidResult
	}
	if receipt.StoppedProcess == nil {
		return false, nil
	}
	source, err := readCompletionSource(ctx, tx, q.Project, run, DevelopmentImplement)
	if err != nil {
		return false, err
	}
	if !receipt.Resumed || receipt.RunID != run {
		return false, ErrStaleRun
	}
	if err = validateStoppedProcessEvidence(ctx, tx, q.Project, *receipt.StoppedProcess, run, source.ResultDigest); err != nil {
		return false, err
	}
	q.ContinuationRun, q.Checkpoint, q.RemainingWork = run, result.Checkpoint, result.RemainingWork
	return true, nil
}
