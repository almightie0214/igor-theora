package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func developmentCandidate(ctx context.Context, d *DevelopmentBinding, m flow.ClaimMaterial) (flow.IntegrationCandidateEvidence, error) {
	var prepared PreparationArtifact
	var gate flow.ReviewGateEvidence
	if err := developmentInput(m, "preparation", &prepared); err != nil {
		return flow.IntegrationCandidateEvidence{}, err
	}
	if err := developmentInput(m, "gate", &gate); err != nil {
		return flow.IntegrationCandidateEvidence{}, err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil {
		return flow.IntegrationCandidateEvidence{}, flow.ErrInvalidResult
	}
	candidateRef := studio.CandidateReference(*prepared.Candidate)
	candidate, err := studio.ReadCandidate(ctx, d.GitRepository, candidateRef)
	if err != nil {
		return flow.IntegrationCandidateEvidence{}, err
	}
	expected := flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(*prepared.Candidate), Gate: gate.Binding.Gate, Head: candidate.Head, Commit: candidate.Commit, Tree: candidate.Tree}
	if candidate.IntegrationGitTarget != d.IntegrationGitTarget || gate.Binding != expected {
		return flow.IntegrationCandidateEvidence{}, flow.ErrInvalidResult
	}
	gated, err := studio.ReadStructuralGate(studio.StructuralGateReference(gate.Binding.Gate))
	if err != nil {
		return flow.IntegrationCandidateEvidence{}, err
	}
	if gated.Candidate != candidateRef || gated.Outcome != studio.StructuralGatePass || gated.Tree != candidate.Tree {
		return flow.IntegrationCandidateEvidence{}, flow.ErrInvalidResult
	}
	implementation, err := studio.ReadImplementation(ctx, d.GitRepository, candidate.Implementation)
	if err != nil {
		return flow.IntegrationCandidateEvidence{}, err
	}
	return flow.IntegrationCandidateEvidence{Binding: gate.Binding, IntegrationGitTargetKey: d.IntegrationGitTarget.RepositoryRefKey, IntegrationBranchRef: d.IntegrationGitTarget.BranchRef, ImplementationCommit: implementation.Commit, PrepareRun: candidate.Preparation.RunID}, nil
}

func (a *agentRuntime) publishDevelopment(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (flow.SettleCommand, error) {
	candidate, err := developmentCandidate(ctx, b.Development, m)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	wanted := flow.ExecutionResources{OperationKeys: []string{b.Development.GitRepository}, EffectKeys: []string{b.Development.IntegrationGitTarget.RepositoryRefKey}}
	if err = a.root.flow.ValidateExecutionResources(ctx, q, wanted); err != nil {
		return flow.SettleCommand{}, err
	}
	if result, handled, err := a.restoreDevelopmentBranch(ctx, q, b, candidate); handled || err != nil {
		return result, err
	}
	admission, err := a.root.flow.AdmitIntegration(ctx, flow.AdmitIntegrationCommand{Request: q, CommandID: "development-publish-" + q.RunID, Candidate: candidate})
	if err != nil {
		return flow.SettleCommand{}, err
	}
	acknowledged := false
	if admission.MutationAllowed {
		var evidence studio.IntegrationPublishEvidence
		publishErr := a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "publish", func() (bool, error) {
			var err error
			evidence, err = PublishAdmittedIntegration(ctx, &admission, b.Development.GitRepository, b.Development.IntegrationGitTarget, func(ctx context.Context) error {
				return a.root.flow.ValidateExecutionOperation(ctx, q, "publish", b.Development.GitRepository)
			})
			return evidence.EffectState == "not_started" || err == nil && evidence.Outcome == "update_acknowledged", err
		})
		if evidence.Outcome == "head_changed" && evidence.EffectState == "not_started" {
			return developmentHeadChangeCommand(q, admission.Intent, evidence)
		}
		// A lost response is observed before any separately authorized CAS retry.
		err = publishErr
		acknowledged = publishErr == nil && evidence.Outcome == "update_acknowledged"
	}
	c := agentResultCommand(q)
	if acknowledged {
		c.Class, c.EffectState = "parked", "settled"
		c.Reason = "publication_confirmation_required"
		c.RemainingWork = "confirm exact publication from drained Git executor"
		return c, nil
	}
	c.Class, c.EffectState = "effect_unknown", "unknown"
	c.Reason = "publication_reconciliation_required"
	c.RemainingWork = "observe exact publication intent and reconcile under current authority"
	return c, err
}

func developmentHeadChangeCommand(q flow.ExecutionRequest, intent flow.IntegrationIntent, evidence studio.IntegrationPublishEvidence) (flow.SettleCommand, error) {
	headChange, err := NormalizeIntegrationHeadChange(intent, evidence)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	return flow.CompleteDevelopmentHeadChangeResult(agentResultCommand(q), q, headChange)
}

func (a *agentRuntime) confirmDevelopment(ctx context.Context, intent flow.IntegrationIntent, target studio.IntegrationGitTarget) (flow.IntegrationConfirmationReceipt, error) {
	target, err := a.publicationIntentTarget(ctx, intent, target)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	evidence, err := ReconcileIntegrationIntent(ctx, intent, target)
	if err != nil {
		// An unavailable/ambiguous target protects this intent without preventing
		// unrelated work from reaching its own effect boundary.
		return flow.IntegrationConfirmationReceipt{}, errors.Join(flow.ErrIntegrationReconciliationRequired, err)
	}
	if evidence.Outcome == "expected_head" || evidence.Outcome == "ref_conflict" {
		return a.recoverDevelopmentPublication(ctx, intent, target)
	}
	command, err := IntegrationConfirmationCommand("development-confirm-"+intent.Identity, intent, evidence)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	return a.root.flow.ConfirmIntegration(ctx, command)
}
