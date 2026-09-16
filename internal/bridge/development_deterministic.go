package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) developmentPrepare(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (flow.SettleCommand, error) {
	d := b.Development
	if q.Integration == nil || !q.Integration.Reserved || q.Integration.IntegrationGitTargetKey != d.IntegrationGitTarget.RepositoryRefKey {
		return flow.SettleCommand{}, flow.ErrInvalidResult
	}
	var implementation studio.ImplementationReference
	if err := developmentInput(m, "implementation", &implementation); err != nil {
		return flow.SettleCommand{}, err
	}
	// The target Artifact selects the pinned key, never an arbitrary path or H.
	var key string
	if err := developmentInput(m, "target", &key); err != nil || key != d.IntegrationGitTarget.RepositoryRefKey {
		return flow.SettleCommand{}, flow.ErrInvalidResult
	}
	if err := a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{OperationKeys: []string{d.GitRepository}}); err != nil {
		return flow.SettleCommand{}, err
	}
	head, err := studio.ObserveIntegrationHead(ctx, d.IntegrationGitTarget)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	command := studio.CandidateCommand{Workspace: studio.WorktreeCommand{Origin: developmentOrigin(q), GitRepository: d.GitRepository, Root: d.WorktreeRoot, BaseCommit: head}, IntegrationGitTarget: d.IntegrationGitTarget, IntegrationBranchRef: d.IntegrationGitTarget.BranchRef, Strategy: studio.CandidateStrategy, Implementation: implementation}
	var evidence flow.DevelopmentPrepareEvidence
	err = a.withDevelopmentEffect(ctx, q, d.GitRepository, "prepare", func() (bool, error) {
		var err error
		evidence, err = PrepareIntegrationEvidence(ctx, q, command, a.developmentLease(q, command.Workspace.Origin))
		return err == nil, err
	})
	if err != nil {
		return flow.SettleCommand{}, err
	}
	return flow.CompleteDevelopmentPrepareResult(agentResultCommand(q), q, evidence)
}

func (a *agentRuntime) developmentGate(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (flow.SettleCommand, error) {
	var prepared PreparationArtifact
	if err := developmentInput(m, "preparation", &prepared); err != nil {
		return flow.SettleCommand{}, err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil {
		return flow.SettleCommand{}, flow.ErrInvalidResult
	}
	command := b.Development.Gate
	if command.Candidate != studio.CandidateReference(*prepared.Candidate) || command.Workspace.GitRepository != b.Development.GitRepository {
		return flow.SettleCommand{}, studio.ErrConflict
	}
	var ref studio.StructuralGateReference
	err := a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "gate", func() (bool, error) {
		var err error
		ref, err = a.store.ExecuteStructuralGate(ctx, command, studio.StructuralGateAuthority{Lease: a.developmentLease(q, command.Workspace.Origin), Current: b.Development.GateCurrent})
		return structuralGateOperationSettled(ref, err), err
	})
	if err != nil {
		var notStarted *studio.GateNotStartedError
		if errors.As(err, &notStarted) {
			c := agentResultCommand(q)
			c.Class, c.EffectState, c.RemainingWork = "parked", "settled", "structural gate did not start: "+err.Error()
			return c, err
		}
		return flow.SettleCommand{}, err
	}
	gate, err := studio.ReadStructuralGate(ref)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	if gate.Outcome == studio.StructuralGateOperationalFailure {
		c := agentResultCommand(q)
		c.Class, c.EffectState = "effect_unknown", "unknown"
		if studio.StructuralGateEffectsSettled(gate) {
			c.Class, c.EffectState = "parked", "settled"
		}
		c.Reason, c.RemainingWork = "structural_gate_operational_failure", "restart structural gate: "+gate.Error
		c.Checkpoint, err = json.Marshal(ref)
		return c, err
	}
	evidence := flow.ReviewGateEvidence{Binding: flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(gate.Candidate), Gate: flow.ReviewGateReference(ref), Head: gate.Head, Commit: gate.Commit, Tree: gate.Tree}, Outcome: string(gate.Outcome)}
	if gate.Outcome == studio.StructuralGateViolation && b.Development.Assignment == "" {
		c := agentResultCommand(q)
		c.Class, c.EffectState, c.RemainingWork = "parked", "settled", flow.GateRepairRequired
		c.Reason = "gate_repair_required"
		c.Checkpoint, err = json.Marshal(flow.GateRepairCheckpoint{Reason: flow.GateRepairRequired, Gate: evidence})
		return c, err
	}
	return flow.CompleteDevelopmentGateResult(agentResultCommand(q), q, evidence)
}
