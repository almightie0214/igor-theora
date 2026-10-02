package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

// The existing Maestro command transports a bounded completion check, never a
// Start or an analysis allowance. Flow and Studio/Crew retain final admission.
func (s *LocalAPIServer) applyExhaustedInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (flow.InvestigationDecision, error) {
	if !item.CompletionRecoveryEligible() || c.Artifact != "" || item.Observation != c.ExpectedObservation {
		return s.runtime.root.flow.RejectExhaustedInvestigation(ctx, c, "owner=flow; condition=current_exhausted_source_required")
	}
	if item.Decision != nil && item.Decision.Action != "observe" && item.Decision.Action != "revise_plan" {
		return s.runtime.root.flow.RejectExhaustedInvestigation(ctx, c, "owner=flow; condition=current_sealed_decision_retained")
	}
	owner := s.runtime.root.flow
	if c.CompletionObservationOnly {
		return s.observeCompletionRecovery(ctx, c, "maestro-conductor", "changed_owner_evidence_after_equivalent_recovery_required")
	}
	if !item.Current {
		return s.observeCompletionRecovery(ctx, c, "flow", "current_source_and_active_scope_required")
	}
	command, err := owner.PlanTaskCompletionRecovery(ctx, c.Project, item.Source.Goal, item.Source.Task)
	if err != nil || command.SourceRun != c.Source {
		return s.observeCompletionRecovery(ctx, c, "flow", "current_completion_path_required")
	}
	evidence, evidenceOwner, err := s.projectDevelopment(c.Project).taskCompletionOwnerEvidence(ctx, command)
	if err != nil {
		return s.observeCompletionRecovery(ctx, c, evidenceOwner, "current_authority_budget_and_settled_effect_evidence_required")
	}
	command.OwnerEvidence = &evidence
	receipt, err := owner.RecoverTaskCompletion(ctx, command)
	if err != nil {
		if condition := completionRecoveryWaitCondition(err); condition != "" {
			return s.observeCompletionRecovery(ctx, c, "flow", condition)
		}
		return flow.InvestigationDecision{}, err
	}
	return s.recordExhaustedRecovery(ctx, c, receipt)
}

func (s *LocalAPIServer) observeCompletionRecovery(ctx context.Context, c flow.InvestigationCommand, owner, condition string) (flow.InvestigationDecision, error) {
	out, err := s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", "owner="+owner+"; condition="+condition, flow.TaskCompletionRecoveryReceipt{})
	if errors.Is(err, flow.ErrRevisionConflict) || errors.Is(err, flow.ErrInvestigation) {
		return s.runtime.root.flow.RejectExhaustedInvestigation(ctx, c, "owner=flow; condition=fresh_current_source_observation_required")
	}
	return out, err
}

// Known owner denials become durable observations; operational errors remain
// errors so the existing command journal can retry the exact delivery.
func completionRecoveryWaitCondition(err error) string {
	if errors.Is(err, flow.ErrDevelopmentExpansion) || errors.Is(err, flow.ErrTaskCompletionStageUnsupported) {
		return "supported_completion_stage_and_dependency_identity_required"
	}
	if errors.Is(err, flow.ErrExecutionResumeBlocked) || errors.Is(err, flow.ErrExecutionHeld) || errors.Is(err, flow.ErrExecutionStartStale) || errors.Is(err, flow.ErrRevisionConflict) || errors.Is(err, flow.ErrResumeDenied) || errors.Is(err, flow.ErrIntegrationReconciliationRequired) || errors.Is(err, flow.ErrStaleRun) {
		return "active_scope_hold_lineage_and_settled_effect_revalidation_required"
	}
	return ""
}

// Resolve the committed owner command before reopening mutable effect/Crew
// evidence. A crash between recovery and its Investigation receipt grants no
// new dispatch and must replay the same result after the source retires.
func (s *LocalAPIServer) replayExhaustedCompletion(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (flow.InvestigationDecision, bool, error) {
	if c.Artifact != "" || !item.CompletionRecoveryEligible() {
		return flow.InvestigationDecision{}, false, nil
	}
	command, err := s.runtime.root.flow.PlanInvestigationTaskCompletionRecovery(ctx, item.Source)
	if err != nil {
		return flow.InvestigationDecision{}, false, nil
	}
	receipt, found, err := s.runtime.root.flow.LookupTaskCompletionRecovery(ctx, command)
	if err != nil || !found {
		return flow.InvestigationDecision{}, false, err
	}
	out, err := s.recordExhaustedRecovery(ctx, c, receipt)
	return out, true, err
}

func (s *LocalAPIServer) recordExhaustedRecovery(ctx context.Context, c flow.InvestigationCommand, receipt flow.TaskCompletionRecoveryReceipt) (flow.InvestigationDecision, error) {
	out, err := s.recordCompletionRecovery(ctx, c, receipt)
	if errors.Is(err, flow.ErrInvestigation) || errors.Is(err, flow.ErrRevisionConflict) {
		return s.runtime.root.flow.RejectExhaustedInvestigation(ctx, c, "owner=flow; condition=current_sealed_decision_retained")
	}
	return out, err
}

// Exact receipt replay precedes mutable owner observation. All command routes
// then share the same current Studio/Crew boundary.
func (s *LocalAPIServer) applyInvestigationOwnerCommand(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (flow.InvestigationDecision, error) {
	owner := s.runtime.root.flow
	if c.Disposition == flow.InvestigationCompletionRecovery {
		if receipt, found, e := s.replayExhaustedCompletion(ctx, c, item); e != nil || found {
			return receipt, e
		}
	}
	currentCrew, crewErr := s.runtime.root.crew.QueryCurrent(ctx, crew.ProjectKey(item.Source.Project))
	current := composeInvestigationOwnerEvidence(item, s.investigationStudioRun(ctx, item), currentCrew, crewErr)
	if c.OwnerObservation == ([32]byte{}) || c.ApplyObservation == ([32]byte{}) || current.ApplyObservation != c.ApplyObservation {
		if c.Disposition == flow.InvestigationCompletionRecovery {
			return owner.RejectExhaustedInvestigation(ctx, c, "owner=bridge; condition=fresh_owner_observation_required")
		}
		return owner.RejectInvestigation(ctx, c, "Owner evidence changed before recovery apply")
	}
	if c.Disposition == flow.InvestigationCompletionRecovery {
		return s.applyExhaustedInvestigation(ctx, c, current)
	}
	if c.Artifact == "" {
		return s.applyDuplicateInvestigation(ctx, c, current)
	}
	return s.applyInvestigationItem(ctx, c, current)
}
