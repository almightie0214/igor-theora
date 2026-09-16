package bridge

import (
	"context"
	"errors"
	"time"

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

func (a *agentRuntime) publishDevelopment(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial, settlement *claimSettlement) (flow.SettleReceipt, error) {
	candidate, err := developmentCandidate(ctx, b.Development, m)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	wanted := flow.ExecutionResources{OperationKeys: []string{b.Development.GitRepository}, EffectKeys: []string{b.Development.IntegrationGitTarget.RepositoryRefKey}}
	if err = a.root.flow.ValidateExecutionResources(ctx, q, wanted); err != nil {
		return flow.SettleReceipt{}, err
	}
	admission, err := a.root.flow.AdmitIntegration(ctx, flow.AdmitIntegrationCommand{Request: q, CommandID: "development-publish-" + q.RunID, Candidate: candidate})
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	acknowledged := false
	if admission.MutationAllowed {
		var evidence studio.IntegrationPublishEvidence
		publishErr := a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "publish", func() (bool, error) {
			var err error
			evidence, err = PublishAdmittedIntegration(ctx, &admission, b.Development.GitRepository, b.Development.IntegrationGitTarget)
			return evidence.EffectState == "not_started" || err == nil && evidence.Outcome == "update_acknowledged", err
		})
		if evidence.Outcome == "head_changed" && evidence.EffectState == "not_started" {
			return a.settleDevelopmentHeadChange(ctx, q, admission.Intent, evidence, settlement)
		}
		// Even a lost/unknown update response permits only read-only reconciliation.
		err = publishErr
		acknowledged = publishErr == nil && evidence.Outcome == "update_acknowledged"
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if acknowledged {
		return a.finishPublishedDevelopment(persist, q, admission.Intent, b.Development.IntegrationGitTarget, settlement)
	}
	settlement.mu.Lock()
	defer settlement.mu.Unlock()
	confirmed, confirmErr := a.confirmDevelopment(persist, admission.Intent, b.Development.IntegrationGitTarget)
	if confirmErr != nil {
		return flow.SettleReceipt{}, errors.Join(err, confirmErr)
	}
	settlement.completed = true
	return flow.SettleReceipt{RunID: q.RunID, Artifacts: confirmed.Artifacts}, nil
}

// A fresh acknowledged executor has joined its Git processes and performed no
// model/workspace writes. Settle its known local effects after exact ref read,
// then confirm semantic publication. Reopen/unknown reconciliation never enters
// this path and cannot free private resource leases from a ref observation alone.
func (a *agentRuntime) finishPublishedDevelopment(ctx context.Context, q flow.ExecutionRequest, intent flow.IntegrationIntent, target studio.IntegrationGitTarget, settlement *claimSettlement) (flow.SettleReceipt, error) {
	evidence, err := ReconcileIntegrationIntent(ctx, intent, target)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	command, err := IntegrationConfirmationCommand("development-confirm-"+intent.Identity, intent, evidence)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.RemainingWork = "confirm exact publication from drained Git executor"
	c.Reason = "publication_confirmation_required"
	if _, err = settlement.settle(ctx, a.root.flow, c); err != nil {
		return flow.SettleReceipt{}, err
	}
	confirmed, err := a.root.flow.ConfirmIntegration(ctx, command)
	return flow.SettleReceipt{RunID: q.RunID, Artifacts: confirmed.Artifacts}, err
}

func (a *agentRuntime) settleDevelopmentHeadChange(ctx context.Context, q flow.ExecutionRequest, intent flow.IntegrationIntent, evidence studio.IntegrationPublishEvidence, settlement *claimSettlement) (flow.SettleReceipt, error) {
	headChange, err := NormalizeIntegrationHeadChange(intent, evidence)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	c, err := flow.CompleteDevelopmentHeadChangeResult(agentResultCommand(q), q, headChange)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return settlement.settleDevelopment(persist, a.root.flow, q, c, "")
}

// ReconcileDevelopment uses the durable intent after restart, without reissuing
// the model, staging objects, or restoring mutation capability.
func (a *agentRuntime) ReconcileDevelopment(ctx context.Context, project flow.ProjectKey, identity string, target studio.IntegrationGitTarget) (flow.IntegrationConfirmationReceipt, error) {
	ctx, done, err := a.begin(ctx)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	defer done()
	intent, err := a.root.flow.QueryIntegrationIntent(ctx, project, identity)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	return a.confirmDevelopment(ctx, intent, target)
}

func (a *agentRuntime) confirmDevelopment(ctx context.Context, intent flow.IntegrationIntent, target studio.IntegrationGitTarget) (flow.IntegrationConfirmationReceipt, error) {
	evidence, err := ReconcileIntegrationIntent(ctx, intent, target)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	command, err := IntegrationConfirmationCommand("development-confirm-"+intent.Identity, intent, evidence)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	return a.root.flow.ConfirmIntegration(ctx, command)
}
