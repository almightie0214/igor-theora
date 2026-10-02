package flow

import (
	"context"
	"database/sql"
)

const InvestigationCompletionRecovery = "completion_recovery"

// Exhausted diagnostics create no new authority. This admission permits only
// recording the existing completion owner's result or a concrete observation.
func validateExhaustedInvestigationRecord(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, recovery TaskCompletionRecoveryReceipt) error {
	if c.Artifact != "" || !item.CompletionRecoveryEligible() {
		return ErrInvestigation
	}
	if item.Decision != nil {
		if item.Decision.Action != "observe" && item.Decision.Action != "revise_plan" {
			return ErrInvestigation
		}
		if item.Decision.Action == "observe" && item.Decision.Observation == c.ExpectedObservation && item.Decision.OwnerObservation == c.OwnerObservation {
			return ErrInvestigation
		}
	}
	if recovery.Reference != "" {
		var stored TaskCompletionRecoveryReceipt
		found, err := loadCommandReceipt(ctx, tx, c.Project, recovery.Command.CommandID, commandDigest("task_completion_recovery", recovery.Command), &stored)
		if err != nil {
			return err
		}
		if !found || commandDigest("receipt", stored) != commandDigest("receipt", recovery) {
			return ErrInvestigation
		}
		return nil
	}
	if item.Observation != c.ExpectedObservation {
		return ErrRevisionConflict
	}
	return nil
}

// This projection requests an owner check, never authorizes a recovery itself.
// A valid proposal still gets its ordinary apply path; only a rejected proposal
// at exhausted allowance may fall back to factual completion recovery.
func (item InvestigationQuery) CompletionRecoveryEligible() bool {
	return item.AnalysisLimitReached && item.completionRecoveryCandidate()
}

// Only ended diagnostics without an applicable proposal can ask the completion
// owner for a factual recovery decision. The allowance check is independent.
func (item InvestigationQuery) completionRecoveryCandidate() bool {
	if item.State == WorkRunning || item.State == WorkPending {
		return false
	}
	if item.Proposal == nil {
		return true
	}
	return item.Decision != nil && (item.Decision.Action == "revise_plan" || item.Decision.CompletionRecovery)
}

// RejectExhaustedInvestigation seals a stale transport command without changing
// the current incident decision. Maestro can close its pending delivery and read
// fresh facts; a user_decision or an already committed recovery is untouched.
func (r Root) RejectExhaustedInvestigation(ctx context.Context, c InvestigationCommand, reason string) (out InvestigationDecision, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if c.Disposition != InvestigationCompletionRecovery || c.Artifact != "" || blank(reason) {
		return out, ErrInvestigation
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("investigation_apply", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		if _, e = readInvestigation(ctx, tx, c.Project, c.Source); e != nil {
			return e
		}
		out = InvestigationDecision{CompletionRecovery: true, Action: "observe", Reason: reason, Observation: c.ExpectedObservation, OwnerObservation: c.OwnerObservation}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}
