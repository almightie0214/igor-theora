package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

const modelRetryPersistenceWait = "model_retry_persistence_uncommitted"

type modelRetryPersistenceError struct{ cause error }

func (e *modelRetryPersistenceError) Error() string { return e.cause.Error() }
func (e *modelRetryPersistenceError) Unwrap() error { return e.cause }

func modelRetryPersistenceBoundary(cause error) error {
	var boundary *transactionBoundaryError
	if errors.As(cause, &boundary) {
		return &modelRetryPersistenceError{cause: cause}
	}
	return cause
}

func modelRetryWait(cause error) error {
	return &toolWaitError{Reasons: []string{modelRetryPersistenceWait}, cause: cause}
}

func modelRetryRecoveryError(cause error) error {
	var persistence *modelRetryPersistenceError
	if errors.As(cause, &persistence) {
		return modelRetryWait(cause)
	}
	return cause
}

// A checkpoint retry disposition abandons one unfinished model attempt. It is
// not a provider termination/usage confirmation and never alters its evidence.
type checkpointRetryDisposition struct {
	Run            AgentRunID
	Dispatch       string
	EvidenceKind   string
	EvidenceDigest []byte
	Purpose        string
	Action         string
	Reason         string
	NextAction     string
	Capabilities   InvocationRecoveryCapabilities
	Charge         modelRetryCharge
	Policy         BudgetSnapshot
}

// This is a supervisory debit, never provider usage or a remote output bound.
type modelRetryCharge struct {
	Invocation string
	Tokens     uint64
	Basis      string
}

// InvocationRecoveryCapabilities describes operations implemented by the
// production adapter. False is an explicit unsupported capability, not a hint
// that Studio should poll or replay a request.
type InvocationRecoveryCapabilities struct {
	Provider, Protocol                             string
	ResponseLookup, Cancellation, TerminationCheck bool
	LateResponse, LateUsage, LocalAbandon          bool
	ProviderManagedEffects                         bool
}

func CodexRecoveryCapabilities() InvocationRecoveryCapabilities {
	return InvocationRecoveryCapabilities{Provider: "openai", Protocol: CodexProtocol, LateResponse: true, LateUsage: true, LocalAbandon: true}
}

func (c InvocationRecoveryCapabilities) supports(scope InvocationScope) bool {
	return c.Provider == scope.Provider && c.Protocol == scope.Protocol
}

type checkpointRecoveryDecision struct {
	Purpose, Action, Reason, NextAction string
	Capabilities                        InvocationRecoveryCapabilities
	Charge                              modelRetryCharge
	Policy                              BudgetSnapshot
}

func decideCheckpointRecovery(b BudgetSummary, out DispatchEvidence, caps InvocationRecoveryCapabilities) checkpointRecoveryDecision {
	purpose := "worker"
	if out.Invocation != nil && out.Invocation.Request.OutputContract == "token_assessment" {
		purpose = "token_supervision"
	}
	d := checkpointRecoveryDecision{Purpose: purpose, Action: "wait_for_evidence", Reason: "recovery_capability_unavailable", NextAction: "configure_recovery_or_wait", Policy: b.Limits}
	if out.Invocation == nil || out.Invocation.NoDispatch || out.Invocation.Result.Terminal.Effect == "ended" {
		d.Action, d.Reason, d.NextAction = "consume_original", "original_attempt_settled", "consume_original_result"
		return d
	}
	d.Capabilities = caps
	if !caps.supports(out.Invocation.Request.Scope) {
		return d
	}
	if caps.ProviderManagedEffects {
		d.Reason, d.NextAction = "provider_effect_uncertain", "confirm_provider_effect"
		return d
	}
	if caps.ResponseLookup || caps.Cancellation || caps.TerminationCheck {
		d.Action, d.Reason, d.NextAction = "confirm_original", "provider_recovery_available", "recover_original_invocation"
		return d
	}
	if !caps.LocalAbandon {
		return d
	}
	charge, allowed := checkpointRetryCharge(b, out)
	if !allowed {
		d.Action, d.Reason, d.NextAction = "wait_for_policy", "budget_uncertainty", "approve_uncertainty_or_confirm_usage"
		return d
	}
	d.Action, d.NextAction, d.Charge = "abandon_and_retry", "admit_new_invocation", charge
	if purpose == "token_supervision" {
		d.Reason = "supervisor_assessment_incomplete"
	} else {
		d.Reason = "worker_checkpoint_incomplete"
	}
	return d
}

// The loop takeover proves the previous local executor no longer owns this
// checkpoint. Intent and response evidence are both retained; neither is treated
// as proof that the provider did not run the request.
func (e *CodexExecutor) retryCheckpointModelCall(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (bool, error) {
	current, _, err := e.store.dispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return false, err
	}
	waiting, err := prepareRunLogUpdate(run, dispatch, publicRunLogUpdate("record/"+dispatch+"/recovery/waiting", current.Operation.Binding.Invocation, "record", dispatch+"/recovery", "recovery_decision", "", "waiting"))
	if err != nil {
		return false, err
	}
	abandoned, err := prepareRunLogUpdate(run, dispatch, publicRunLogUpdate("record/"+dispatch+"/recovery/abandoned", current.Operation.Binding.Invocation, "record", dispatch+"/recovery", "recovery_decision", "", "abandoned"))
	if err != nil {
		return false, err
	}
	retry := false
	var publication runLogCommit
	err = e.store.transactionAfterCommit(ctx, func(tx *sql.Tx) error {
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
		if out.Dispatch != dispatch || out.Operation.Binding.AgentRun != string(run) || out.Invocation == nil || out.Invocation.NoDispatch || out.Invocation.Result.Terminal.Effect == "ended" {
			return nil
		}
		completed, err := checkpointAttemptComplete(ctx, tx, run, out)
		if err != nil {
			return err
		}
		if completed {
			return ErrConflict
		}
		retry, err = recordCheckpointRetry(ctx, tx, run, dispatch, kind, out, raw, e.recovery)
		if err != nil {
			return err
		}
		prepared := waiting
		if retry {
			prepared = abandoned
		}
		return publication.appendPreparedTx(ctx, tx, prepared)
	}, func() { publication.publishLocked(e.store) })
	err = modelRetryPersistenceBoundary(err)
	if err != nil || !retry {
		return retry, err
	}
	e.store.signalAvailability()
	return true, nil
}

func checkpointAttemptComplete(ctx context.Context, tx *sql.Tx, run AgentRunID, out DispatchEvidence) (bool, error) {
	var completed int
	if out.Invocation.Request.OutputContract == "token_assessment" {
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_token_results r JOIN studio_token_invocations i ON i.event=r.event WHERE i.run_id=? AND i.invocation=?)`, run, out.Invocation.Request.ID).Scan(&completed)
		return completed != 0, err
	}
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_progress WHERE run_id=? AND json_extract(checkpoint,'$.Invocation')=?)`, run, out.Invocation.Request.ID).Scan(&completed)
	return completed != 0, err
}

func recordCheckpointRetry(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch, kind string, out DispatchEvidence, raw []byte, caps InvocationRecoveryCapabilities) (bool, error) {
	if found, err := checkpointRetryRecord(ctx, tx, run, dispatch); err != nil || found {
		return found, err
	}
	head, b, err := loadCallBudget(ctx, tx, run)
	if err != nil {
		return false, err
	}
	decision := decideCheckpointRecovery(b, out, caps)
	if decision.Action != "abandon_and_retry" {
		return false, recordCheckpointRecoveryWait(ctx, tx, run, dispatch, kind, raw, decision)
	}
	d := checkpointRetryDisposition{run, dispatch, kind, responseDigest(raw), decision.Purpose, decision.Action, decision.Reason, decision.NextAction, decision.Capabilities, decision.Charge, decision.Policy}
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
	b.ModelRetryCharges = append(b.ModelRetryCharges, decision.Charge)
	b.appendSettlement(out, "model-retry", "abandoned", "studio-response:"+dispatch+"/model-retry", true)
	if err := saveBudget(ctx, tx, head, &b); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_http_responses(dispatch,record_id,sequence,kind,evidence,digest) SELECT ?,'model-retry',COALESCE(MAX(sequence),0)+1,'retry_disposition',?,? FROM studio_http_responses WHERE dispatch=?`, dispatch, body, responseDigest(body), dispatch)
	if err != nil {
		return false, err
	}
	return true, nil
}

func recordCheckpointRecoveryWait(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch, kind string, raw []byte, decision checkpointRecoveryDecision) error {
	d := checkpointRetryDisposition{run, dispatch, kind, responseDigest(raw), decision.Purpose, decision.Action, decision.Reason, decision.NextAction, decision.Capabilities, decision.Charge, decision.Policy}
	body, err := json.Marshal(d)
	if err != nil {
		return err
	}
	// The assessment identity changes only with its policy, capability or source
	// evidence. Reobservation preserves every prior decision without duplicates.
	id := fmt.Sprintf("model-recovery-%x", responseDigest(body))
	var existing []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_http_responses WHERE dispatch=? AND record_id=?`, dispatch, id).Scan(&existing)
	if err == nil {
		if !bytes.Equal(existing, body) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_http_responses(dispatch,record_id,sequence,kind,evidence,digest) SELECT ?,?,COALESCE(MAX(sequence),0)+1,'recovery_decision',?,? FROM studio_http_responses WHERE dispatch=?`, dispatch, id, body, responseDigest(body), dispatch)
	if err != nil {
		return err
	}
	return nil
}

func checkpointRetryCharge(b BudgetSummary, out DispatchEvidence) (modelRetryCharge, bool) {
	// Unknown usage is retained, never zeroed to satisfy an explicit cap.
	if b.Limits.InputTokens != nil || b.Limits.OutputTokens != nil || b.Limits.ReasoningTokens != nil || b.Limits.CostMicros != nil {
		return modelRetryCharge{}, false
	}
	charge := modelRetryCharge{out.Invocation.Request.ID, uint64(max(0, out.Context.EstimatedInputTokens)) + uint64(max(0, out.Context.ReserveTokens)), "encoded_input_estimate_plus_output_reserve"}
	return charge, charge.Tokens != 0
}

func observeCheckpointRetry(b *BudgetSummary, out DispatchEvidence) error {
	if slices.ContainsFunc(b.InvocationMeters, func(m InvocationMeterReceipt) bool { return m.Invocation == out.Invocation.Request.ID }) {
		return nil
	}
	receipt := InvocationMeterReceipt{Invocation: out.Invocation.Request.ID, Scope: out.Invocation.Request.Scope}
	if out.Invocation.Request.OutputContract == "token_assessment" {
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
 AND NOT EXISTS(SELECT 1 FROM studio_http_responses confirmed WHERE confirmed.dispatch=i.dispatch AND confirmed.kind='confirmation' AND json_extract(confirmed.evidence,'$.Effect') IN ('ended','not_dispatched'))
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
		retry, err := e.retryCheckpointModelCall(ctx, lane, run, dispatch)
		if err != nil {
			return err
		}
		if !retry {
			if err = e.waitForUnresolvedModelCall(ctx, lane, run, dispatch); err != nil {
				return err
			}
		}
	}
	return nil
}

// A false retry result is not itself uncertainty: settled no-send and terminal
// responses also return false. Only a still-unknown original requests owner wait.
func (e *CodexExecutor) waitForUnresolvedModelCall(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) error {
	out, _, err := e.store.dispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return err
	}
	if out.Invocation == nil || out.Invocation.NoDispatch || out.Invocation.Result.Terminal.Effect == "ended" {
		return nil
	}
	reason, err := e.store.tokenUsageWaitReason(ctx, run)
	if err != nil {
		return err
	}
	return tokenWait(reason, nil)
}
