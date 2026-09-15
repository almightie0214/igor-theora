package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
)

// A checkpoint retry disposition abandons one unfinished model attempt. It is
// not a provider termination/usage confirmation and never alters its evidence.
type checkpointRetryDisposition struct {
	Run            AgentRunID
	Dispatch       string
	EvidenceKind   string
	EvidenceDigest []byte
	Reason         string
	Charge         modelRetryCharge
}

// This is a supervisory debit, never provider usage or a remote output bound.
type modelRetryCharge struct {
	Invocation string
	Tokens     uint64
	Basis      string
}

// Retry eligibility is defined by the durable work checkpoint, not by a list of
// transport phases. An attempt without an ended model result cannot advance the
// checkpoint; its original remote effect and usage remain unknown.
func retryableCheckpointAttempt(out DispatchEvidence) bool {
	if out.OAuth == nil || out.OAuth.NoDispatch || !codexProtocol(out.OAuth.Request.Scope.Protocol) {
		return false
	}
	return out.OAuth.Result.Terminal.Effect != "ended"
}

// The loop takeover proves the previous local executor no longer owns this
// checkpoint. Intent and response evidence are both retained; neither is treated
// as proof that the provider did not run the request.
func (e *CodexExecutor) retryCheckpointModelCall(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (bool, error) {
	if err := e.store.invocationEffectFence(ctx, lane, run, InvocationResult{}); err != nil {
		return false, err
	}
	retry := false
	err := e.store.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var raw []byte
		var kind string
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(r.evidence,i.evidence),CASE WHEN r.dispatch IS NULL THEN 'intent' ELSE 'response' END
 FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response'
 WHERE i.run_id=? AND i.dispatch=?`, run, dispatch).Scan(&raw, &kind); err != nil {
			return err
		}
		var out DispatchEvidence
		if err := json.Unmarshal(raw, &out); err != nil {
			return err
		}
		if out.Dispatch != dispatch || out.Reservation.Binding.AgentRun != string(run) || !retryableCheckpointAttempt(out) {
			return nil
		}
		var completed int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_progress WHERE run_id=? AND json_extract(checkpoint,'$.Invocation')=?`, run, out.OAuth.Request.ID).Scan(&completed); err != nil {
			return err
		}
		if completed != 0 {
			return ErrConflict
		}
		var err error
		retry, err = recordCheckpointRetry(ctx, tx, run, dispatch, kind, out, raw)
		return err
	})
	if err != nil || !retry {
		return retry, err
	}
	if err := e.drainSettlement(ctx, run, dispatch); err != nil {
		return false, err
	}
	e.store.signalAvailability()
	return true, nil
}

func recordCheckpointRetry(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch, kind string, out DispatchEvidence, raw []byte) (bool, error) {
	head, b, err := loadCallBudget(ctx, tx, run)
	if err != nil {
		return false, err
	}
	charge, allowed := checkpointRetryCharge(b, out)
	if !allowed {
		return false, nil
	}
	if found, err := checkpointRetryRecord(ctx, tx, run, dispatch); err != nil || found {
		return found, err
	}
	d := checkpointRetryDisposition{run, dispatch, kind, responseDigest(raw), "checkpoint_incomplete", charge}
	body, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	if b.callOutcome(out) != "effect_unknown" {
		return false, nil
	}
	if err := observeCheckpointRetry(&b, out); err != nil {
		return false, err
	}
	b.UnsettledEffects = slices.DeleteFunc(b.UnsettledEffects, func(id string) bool { return id == dispatch })
	b.ModelRetryCharges = append(b.ModelRetryCharges, charge)
	b.appendSettlement(out, "model-retry", "abandoned", "studio-response:"+dispatch+"/model-retry", true)
	if err := saveBudget(ctx, tx, head, &b); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_http_responses(dispatch,record_id,sequence,kind,evidence,digest) SELECT ?,'model-retry',COALESCE(MAX(sequence),0)+1,'retry_disposition',?,? FROM studio_http_responses WHERE dispatch=?`, dispatch, body, responseDigest(body), dispatch)
	return err == nil, err
}

func checkpointRetryCharge(b BudgetSummary, out DispatchEvidence) (modelRetryCharge, bool) {
	// Unknown usage is retained, never zeroed to satisfy an explicit cap.
	if b.Limits.InputTokens != nil || b.Limits.OutputTokens != nil || b.Limits.ReasoningTokens != nil || b.Limits.CostMicros != nil {
		return modelRetryCharge{}, false
	}
	charge := modelRetryCharge{out.OAuth.Request.ID, uint64(max(0, out.Context.EstimatedInputTokens)) + uint64(max(0, out.Context.ReserveTokens)), "encoded_input_estimate_plus_output_reserve"}
	return charge, charge.Tokens != 0
}

func observeCheckpointRetry(b *BudgetSummary, out DispatchEvidence) error {
	if slices.ContainsFunc(b.InvocationMeters, func(m InvocationMeterReceipt) bool { return m.Invocation == out.OAuth.Request.ID }) {
		return nil
	}
	receipt := InvocationMeterReceipt{Invocation: out.OAuth.Request.ID, Scope: out.OAuth.Request.Scope}
	if out.OAuth.Request.OutputContract == "token_assessment" {
		receipt.Purpose = "token_supervision"
	}
	if err := b.ObserveInvocationMeter(receipt); err != nil {
		return err
	}
	if b.Steps == math.MaxUint64 {
		return ErrConflict
	}
	b.Steps++
	return nil
}

func (s *Store) retriedModelCall(ctx context.Context, run AgentRunID, dispatch string) (bool, error) {
	return checkpointRetryRecord(ctx, s.db, run, dispatch)
}

type checkpointRetryQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkpointRetryRecord(ctx context.Context, q checkpointRetryQuerier, run AgentRunID, dispatch string) (bool, error) {
	var body, digest, intent, response []byte
	err := q.QueryRowContext(ctx, `SELECT retry.evidence,retry.digest,i.evidence,original.evidence
 FROM studio_http_responses retry JOIN studio_http_intents i ON i.dispatch=retry.dispatch
 LEFT JOIN studio_http_responses original ON original.dispatch=retry.dispatch AND original.kind='response'
 WHERE i.run_id=? AND retry.dispatch=? AND retry.kind='retry_disposition'`, run, dispatch).Scan(&body, &digest, &intent, &response)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var d checkpointRetryDisposition
	if json.Unmarshal(body, &d) != nil || d.Run != run || d.Dispatch != dispatch || !bytes.Equal(digest, responseDigest(body)) {
		return false, ErrConflict
	}
	original := intent
	if d.EvidenceKind == "response" {
		original = response
	} else if d.EvidenceKind != "intent" {
		return false, ErrConflict
	}
	if len(original) == 0 || !bytes.Equal(d.EvidenceDigest, responseDigest(original)) {
		return false, ErrConflict
	}
	return true, nil
}

func (e *CodexExecutor) retryCheckpointModelCalls(ctx context.Context, lane LaneRef, run AgentRunID) error {
	rows, err := e.store.db.QueryContext(ctx, `SELECT i.dispatch FROM studio_http_intents i
 LEFT JOIN studio_http_responses response ON response.dispatch=i.dispatch AND response.kind='response'
 LEFT JOIN studio_http_responses retry ON retry.dispatch=i.dispatch AND retry.kind='retry_disposition'
 WHERE i.run_id=? AND retry.dispatch IS NULL
 AND (response.dispatch IS NULL OR COALESCE(json_extract(response.evidence,'$.OAuth.Result.terminal.effect'),'')<>'ended')
 ORDER BY i.rowid`, run)
	if err != nil {
		return err
	}
	var dispatches []string
	for rows.Next() {
		var dispatch string
		if err := rows.Scan(&dispatch); err != nil {
			rows.Close()
			return err
		}
		dispatches = append(dispatches, dispatch)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, dispatch := range dispatches {
		if _, err := e.retryCheckpointModelCall(ctx, lane, run, dispatch); err != nil {
			return err
		}
	}
	return nil
}
