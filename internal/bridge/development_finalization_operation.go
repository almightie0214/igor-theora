package bridge

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) finalizationWorkspace(ctx context.Context, submission studio.ImplementationSubmission, repository string) (studio.WorktreeReceipt, error) {
	m, err := a.store.WorkExecutionManifest(ctx, submission.Project, submission.WorkExecution)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	if m.ID != submission.AgentRun || m.Digest != submission.ManifestDigest {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	w, err := a.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return w, err
	}
	if w.GitRepository != repository || w.Owner != submission.WorkspaceOwner || w.Origin.WorkUnit != submission.WorkspaceWorkUnit || w.Origin.RunID != submission.WorkspaceExecution {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	return w, nil
}

func (a *agentRuntime) reconcileFinalizationOperation(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) error {
	q := source.Request
	var submission studio.ImplementationSubmission
	if err := developmentInput(source.Material, "submission", &submission); err != nil {
		return err
	}
	if q.Handoff == nil || q.Handoff.SourceRun != submission.WorkExecution || q.Handoff.SubmissionDigest != source.Material.Inputs["submission"].Digest {
		return studio.ErrConflict
	}
	w, err := a.finalizationWorkspace(ctx, submission, source.Operation.Key)
	if err != nil {
		return err
	}
	c := studio.ImplementationRecoveryCommand{Worktree: w, Submission: submission, Finalization: studio.ImplementationFinalization{WorkUnit: string(q.WorkUnit), RunID: q.RunID}}
	observed, err := a.store.ObserveImplementationRecovery(ctx, c)
	if err != nil {
		return err
	}
	if !observed.EffectsSettled {
		if err = a.withDevelopmentRecovery(ctx, source, func() error {
			_, nativeErr := a.store.CompleteImplementationRecovery(ctx, c, a.finalizationRecoveryLease(source, b, w))
			return nativeErr
		}); err != nil {
			return err
		}
		observed, err = a.store.ObserveImplementationRecovery(ctx, c)
		if err != nil {
			return err
		}
	}
	return a.acceptFinalizationReceipt(ctx, source, observed.Digest)
}

func (a *agentRuntime) acceptFinalizationReceipt(ctx context.Context, source flow.ExecutionOperationSource, digest [32]byte) error {
	q := source.Request
	var submission studio.ImplementationSubmission
	if err := developmentInput(source.Material, "submission", &submission); err != nil {
		return err
	}
	finalization := studio.ImplementationFinalization{WorkUnit: string(q.WorkUnit), RunID: q.RunID}
	receipt, found, err := a.store.ReplayImplementationFinalization(ctx, submission, finalization)
	if err != nil || !found {
		return errors.Join(studio.ErrConflict, err)
	}
	result, err := completeDevelopmentFinalizationResult(ctx, source.Operation.Key, agentResultCommand(q), q, source.Material, submission, receipt.Reference)
	if err != nil {
		return err
	}
	_, err = a.root.flow.AcceptExecutionOperationResult(ctx, source, digest, result, "")
	return err
}

// Git's index lock is metadata of this authenticated allocation, not a writable
// workspace path. Only the exact metadata object uses the active repository
// operation; every other path retains the original physical resource check.
func (a *agentRuntime) finalizationLease(q flow.ExecutionRequest, material flow.ClaimMaterial, b AgentBinding, w studio.WorktreeReceipt) studio.WorktreeLeasePort {
	return studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != w.Origin {
			return studio.ErrConflict
		}
		if path != filepath.Join(w.GitDir, "index.lock") {
			return a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
		}
		if err := validateAllocationMetadata(ctx, w); err != nil {
			return err
		}
		if err := a.root.flow.ValidateExecutionOperation(ctx, q, "finalize", w.GitRepository); err != nil {
			return err
		}
		return a.validateOperationCrew(ctx, flow.ExecutionOperationSource{Request: q, Material: material}, b)
	}}
}

func (a *agentRuntime) finalizationRecoveryLease(source flow.ExecutionOperationSource, b AgentBinding, w studio.WorktreeReceipt) studio.WorktreeLeasePort {
	regular := a.operationRecoveryLease(source, b, w.Origin)
	return studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if path != filepath.Join(w.GitDir, "index.lock") {
			return regular.Validate(ctx, origin, path)
		}
		if origin != w.Origin || source.Operation.Key != w.GitRepository {
			return studio.ErrConflict
		}
		if err := validateAllocationMetadata(ctx, w); err != nil {
			return err
		}
		if err := a.root.flow.ValidateExecutionOperationRecovery(ctx, source, flow.ExecutionResources{WritePaths: []string{w.Path}, OperationKeys: []string{w.GitRepository}}); err != nil {
			return err
		}
		return a.validateOperationCrew(ctx, source, b)
	}}
}

func validateAllocationMetadata(ctx context.Context, w studio.WorktreeReceipt) error {
	current, err := studio.ReadWorktreeReceipt(ctx, w.Path)
	if err != nil {
		return err
	}
	if current != w || w.GitDir == "" {
		return studio.ErrConflict
	}
	return nil
}
