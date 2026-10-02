package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) developmentPrepare(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (flow.SettleCommand, error) {
	if evidence, found, err := a.replayPreparationOperation(ctx, q, b); found || err != nil {
		if err != nil {
			return flow.SettleCommand{}, err
		}
		return completeDevelopmentPreparationResult(ctx, b.Development.GitRepository, q, evidence)
	}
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
	return completeDevelopmentPreparationResult(ctx, b.Development.GitRepository, q, evidence)
}

func (a *agentRuntime) developmentFinalize(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (flow.SettleCommand, error) {
	var submission studio.ImplementationSubmission
	if err := developmentInput(material, "submission", &submission); err != nil {
		return flow.SettleCommand{}, err
	}
	if q.Handoff == nil || q.Handoff.SourceRun != submission.WorkExecution || q.Handoff.SubmissionDigest != material.Inputs["submission"].Digest {
		return flow.SettleCommand{}, studio.ErrConflict
	}
	finalization := studio.ImplementationFinalization{WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch}
	receipt, found, err := a.store.ReplayImplementationFinalization(ctx, submission, finalization)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	if found {
		return completeDevelopmentFinalizationResult(ctx, b.Development.GitRepository, agentResultCommand(q), q, material, submission, receipt.Reference)
	}
	workspace, err := a.finalizationWorkspace(ctx, submission, b.Development.GitRepository)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	lease := a.finalizationLease(q, material, b, workspace)
	started := time.Now()
	var ref studio.ImplementationReference
	err = a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "finalize", func() (bool, error) {
		if _, beginErr := a.store.BeginImplementationFinalization(ctx, submission, finalization); beginErr != nil {
			return false, beginErr
		}
		manifest, checkedWorkspace, openErr := a.store.OpenImplementationSubmission(ctx, submission, lease)
		if openErr != nil {
			return false, openErr
		}
		if checkedWorkspace != workspace {
			return false, studio.ErrConflict
		}
		var captureErr error
		ref, captureErr = a.captureFinalizedImplementation(ctx, submission, finalization, manifest, workspace, lease)
		if captureErr != nil {
			return false, captureErr
		}
		_, completeErr := a.store.CompleteImplementationFinalization(ctx, submission, finalization, elapsedMilliseconds(started), ref)
		return completeErr == nil, completeErr
	})
	if err != nil {
		return flow.SettleCommand{}, err
	}
	return completeDevelopmentFinalizationResult(ctx, b.Development.GitRepository, agentResultCommand(q), q, material, submission, ref)
}

func completeDevelopmentFinalizationResult(ctx context.Context, repository string, base flow.SettleCommand, q flow.ExecutionRequest, material flow.ClaimMaterial, submission studio.ImplementationSubmission, ref studio.ImplementationReference) (flow.SettleCommand, error) {
	implementation, err := studio.ReadImplementation(ctx, repository, ref)
	if err != nil {
		return base, err
	}
	base.Completion = &flow.CompletionEvidence{Commit: implementation.Commit, Tree: implementation.Tree, Evidence: []string{ref.Object}}
	evidence := flow.DevelopmentFinalizationEvidence{
		Implementation:   flow.DevelopmentImplementationReference{Object: ref.Object, Digest: ref.Digest},
		Result:           submission.Summary,
		SubmissionDigest: submission.SubmissionDigest,
	}
	return flow.CompleteDevelopmentFinalizationResult(base, q, material.WorkUnit, evidence)
}

func completeDevelopmentPreparationResult(ctx context.Context, repository string, q flow.ExecutionRequest, evidence flow.DevelopmentPrepareEvidence) (flow.SettleCommand, error) {
	base := agentResultCommand(q)
	if evidence.Candidate != nil {
		candidate, err := studio.ReadCandidate(ctx, repository, studio.CandidateReference(*evidence.Candidate))
		if err != nil {
			return base, err
		}
		base.Completion = &flow.CompletionEvidence{Commit: candidate.Commit, Tree: candidate.Tree, Evidence: []string{evidence.Candidate.Object}}
	}
	return flow.CompleteDevelopmentPrepareResult(base, q, evidence)
}

func (a *agentRuntime) captureFinalizedImplementation(ctx context.Context, submission studio.ImplementationSubmission, finalization studio.ImplementationFinalization, manifest studio.RunManifest, workspace studio.WorktreeReceipt, lease studio.WorktreeLeasePort) (studio.ImplementationReference, error) {
	commit, err := studio.CommitImplementation(ctx, workspace, submission, lease)
	if err != nil {
		return studio.ImplementationReference{}, fmt.Errorf("commit sealed submission: %w", err)
	}
	command := studio.ImplementationCommand{Worktree: workspace, Commit: commit, SourceAgentRun: manifest.ID, Finalization: finalization, ExcludedInventory: submission.ExcludedInventory}
	source := manifest.Admission.Origin.WorkExecution
	if source == nil {
		return studio.ImplementationReference{}, studio.ErrConflict
	}
	var ref studio.ImplementationReference
	switch submission.WorkKind {
	case "fix":
		ref, err = a.captureDevelopmentFix(ctx, manifest, workspace, command, lease)
	case "implement":
		if source.ContinuationRun != "" || len(source.ReplacedRuns) != 0 || workspace.Origin.RunID != source.RunID {
			ref, err = a.store.CaptureContinuedImplementation(ctx, manifest, workspace, command, lease)
		} else {
			ref, err = studio.CaptureImplementation(ctx, command, lease)
		}
	default:
		err = studio.ErrConflict
	}
	if err != nil {
		return studio.ImplementationReference{}, fmt.Errorf("capture sealed submission: %w", err)
	}
	return ref, nil
}

func elapsedMilliseconds(start time.Time) uint64 {
	elapsed := time.Since(start)
	milliseconds := uint64(elapsed / time.Millisecond)
	if elapsed%time.Millisecond != 0 {
		milliseconds++
	}
	return milliseconds
}

func (a *agentRuntime) developmentGate(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (flow.SettleCommand, error) {
	learning, err := a.developmentLearningCandidates(ctx, b.Development.GitRepository, m)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	if observed, found, err := a.replayGateOperation(ctx, q, b); found || err != nil {
		if err != nil {
			return flow.SettleCommand{}, err
		}
		return developmentGateResult(q, observed.Reference, *observed.Receipt, learning)
	}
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
	err = a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "gate", func() (bool, error) {
		var err error
		ref, err = a.store.ExecuteStructuralGate(ctx, command, studio.StructuralGateAuthority{Lease: a.developmentLease(q, command.Workspace.Origin), Current: b.Development.GateCurrent})
		return structuralGateOperationSettled(ref, err), err
	})
	if err != nil {
		var notStarted *studio.GateNotStartedError
		if errors.As(err, &notStarted) {
			c := agentResultCommand(q)
			c.Class, c.EffectState, c.RemainingWork = "parked", "settled", "structural gate did not start: "+err.Error()
			c.Reason = "gate_not_started"
			return c, err
		}
		return flow.SettleCommand{}, err
	}
	gate, err := studio.ReadStructuralGate(ref)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	return developmentGateResult(q, ref, gate, learning)
}

func developmentGateResult(q flow.ExecutionRequest, ref studio.StructuralGateReference, gate studio.StructuralGateArtifact, learning []studio.LearningCandidateReceipt) (flow.SettleCommand, error) {
	var err error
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
	evidence := flow.ReviewGateEvidence{Binding: flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(gate.Candidate), Gate: flow.ReviewGateReference(ref), Head: gate.Head, Commit: gate.Commit, Tree: gate.Tree}, Outcome: string(gate.Outcome), PolicyDigest: gate.PolicyDigest, LearningCandidates: flowLearningCandidates(learning)}
	return flow.CompleteDevelopmentGateResult(agentResultCommand(q), q, evidence)
}

func (a *agentRuntime) developmentLearningCandidates(ctx context.Context, repository string, material flow.ClaimMaterial) ([]studio.LearningCandidateReceipt, error) {
	var ref studio.ImplementationReference
	if err := developmentInput(material, "implementation", &ref); err != nil {
		var prepared PreparationArtifact
		if err = developmentInput(material, "preparation", &prepared); err != nil || prepared.Candidate == nil || prepared.Conflict != nil {
			return nil, fmt.Errorf("learning implementation input: %w", err)
		}
		candidate, err := studio.ReadCandidate(ctx, repository, studio.CandidateReference(*prepared.Candidate))
		if err != nil {
			return nil, fmt.Errorf("learning candidate read: %w", err)
		}
		ref = candidate.Implementation
	}
	implementation, err := studio.ReadImplementation(ctx, repository, ref)
	if err != nil {
		return nil, fmt.Errorf("learning implementation read: %w", err)
	}
	candidates, err := a.store.LearningCandidatesForImplementation(ctx, implementation)
	if err != nil {
		return nil, fmt.Errorf("learning submission read: %w", err)
	}
	return candidates, nil
}

func flowLearningCandidates(candidates []studio.LearningCandidateReceipt) []flow.LearningCandidateReference {
	if len(candidates) == 0 {
		return nil
	}
	out := make([]flow.LearningCandidateReference, len(candidates))
	for i, candidate := range candidates {
		raw, _ := json.Marshal(candidate)
		out[i] = flow.LearningCandidateReference{ID: candidate.ID, CandidateDigest: candidate.Digest, EvidenceDigest: studio.LearningEvidenceDigest(candidate), Visibility: string(candidate.Visibility), Candidate: raw, PublicationAuthorized: candidate.Visibility == studio.Shared}
	}
	return out
}
