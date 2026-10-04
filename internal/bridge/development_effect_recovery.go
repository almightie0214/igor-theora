package bridge

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Owners expose original receipts before Flow considers a new claim. A binding
// supplies configured paths; it never grants recovery or mutation authority.
type operationBinding func(context.Context, flow.ExecutionOperationSource) (AgentBinding, error)

func (a *agentRuntime) reconcileExecutionOperations(ctx context.Context, project flow.ProjectKey, binding operationBinding) error {
	_ = a.reconcileKnowledge(ctx, project)
	pending, err := a.root.flow.PendingExecutionOperations(ctx, project)
	if err != nil {
		return err
	}
	for _, source := range pending {
		if strings.HasPrefix(source.Operation.ID, "snapshot-") {
			if err = a.reconcileStoppedSnapshot(ctx, project, source); err != nil && !ownerOperationBlocked(err) {
				return err
			}
			continue
		}
		if !strings.HasPrefix(source.Operation.ID, "process-") && !strings.HasPrefix(source.Operation.ID, "file-") {
			if err = a.reconcileOwnerOperation(ctx, project, source, binding); err != nil && !ownerOperationBlocked(err) {
				return err
			}
			continue
		}
		m, err := a.store.WorkExecutionManifest(ctx, string(project), source.RunID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err = a.reconcileToolOperation(ctx, project, source, m); err != nil {
			return err
		}
	}
	if binding != nil {
		return a.reconcileStoppedOwnerGates(ctx, project, binding)
	}
	return nil
}

// These owner decisions retain their original operation/resource protection.
// They must not turn a blocked checkout into a project-wide dispatch outage.
func ownerOperationBlocked(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return errors.Is(err, studio.ErrConflict) || errors.Is(err, studio.ErrGitOwnerUnknown) || errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, studio.ErrProcessAuthority) ||
		errors.Is(err, flow.ErrStaleRun) || errors.Is(err, flow.ErrOperationOwnerActive) || errors.Is(err, flow.ErrOperationContended) ||
		errors.Is(err, flow.ErrOperationProtected) || errors.Is(err, flow.ErrExecutionResumeBlocked) ||
		errors.Is(err, flow.ErrResumeDenied) || errors.Is(err, flow.ErrIntegrationReconciliationRequired)
}

func (a *agentRuntime) reconcileOwnerOperation(ctx context.Context, project flow.ProjectKey, pending flow.PendingExecutionOperation, binding operationBinding) error {
	source, err := a.root.flow.ReadExecutionOperationSource(ctx, project, pending.RunID, pending.Operation.ID)
	if err != nil {
		return err
	}
	switch source.Operation.ID {
	case "handoff-snapshot":
		return a.reconcileHandoffSnapshot(ctx, source)
	case "perspective-snapshot":
		return a.reconcilePerspectiveSnapshot(ctx, source)
	case "seal-submission", "finalize":
		found, err := a.reconcileImplementationReceipt(ctx, source)
		if !errors.Is(err, studio.ErrGitOwnerUnknown) && (err != nil || found) {
			return err
		}
	}
	if binding == nil {
		return nil
	}
	b, err := binding(ctx, source)
	if err != nil {
		return err
	}
	switch source.Operation.ID {
	case "seal-submission":
		return a.reconcileSubmissionPreservation(ctx, source, b)
	case "workspace":
		return a.reconcileWorkspaceOperation(ctx, source, b)
	case "gate":
		return a.reconcileGateOperation(ctx, source, b)
	case "prepare":
		return a.reconcilePreparationOperation(ctx, source, b)
	case "finalize":
		return a.reconcileFinalizationOperation(ctx, source, b)
	}
	return nil
}

func (a *agentRuntime) reconcileImplementationReceipt(ctx context.Context, source flow.ExecutionOperationSource) (bool, error) {
	if source.Operation.ID == "seal-submission" {
		return a.acceptSubmissionReceipt(ctx, source)
	}
	digest, found, err := a.store.ReconcileImplementationFinalization(ctx, source.Request.RunID)
	if err != nil || !found {
		return found, err
	}
	return true, a.acceptFinalizationReceipt(ctx, source, digest)
}

func (a *agentRuntime) confirmOwnerOperation(ctx context.Context, source flow.ExecutionOperationSource, digest [32]byte) error {
	q := source.Request
	command := flow.ConfirmExecutionOperationCommand{Project: q.Project, CommandID: source.Operation.ID + "-" + q.RunID + "-confirm", RunID: q.RunID, Operation: source.Operation, Receipt: digest, Source: &source}
	_, err := a.root.flow.ConfirmExecutionOperation(ctx, command)
	return err
}

func (a *agentRuntime) reconcileToolOperation(ctx context.Context, project flow.ProjectKey, source flow.PendingExecutionOperation, m studio.RunManifest) error {
	kind, prefix := "process", "process-"+string(m.ID)+"-"
	if strings.HasPrefix(source.Operation.ID, "file-") {
		kind, prefix = "file", "file-"+string(m.ID)+"-"
	}
	if !strings.HasPrefix(source.Operation.ID, prefix) {
		return studio.ErrConflict
	}
	call := strings.TrimPrefix(source.Operation.ID, prefix)
	for cursor := ""; ; {
		effects, err := a.store.ToolEffects(ctx, m.Admission.Lane, m.ID, cursor, 100)
		if err != nil {
			return err
		}
		for _, effect := range effects {
			if effect.Call != call || effect.Kind != kind {
				continue
			}
			if effect.Status == studio.ToolEffectUnknown {
				// An intent is also unknown while its executor is still running.
				// Only the original executor or exact cleanup evidence can end it.
				return a.releaseToolWriter(ctx, project, source, effect)
			}
			command := flow.ConfirmExecutionOperationCommand{Project: project, CommandID: source.Operation.ID + "-confirm", RunID: source.RunID, Operation: source.Operation, Receipt: effect.ReceiptDigest}
			_, err = a.root.flow.ConfirmExecutionOperation(ctx, command)
			return err
		}
		if len(effects) < 100 {
			digest, err := a.store.AbsentToolEffectDigest(ctx, m.Admission.Lane, m.ID, kind, call)
			if err != nil {
				return err
			}
			command := flow.ConfirmExecutionOperationCommand{Project: project, CommandID: source.Operation.ID + "-not-started", RunID: source.RunID, Operation: source.Operation, Receipt: digest, NotStarted: true}
			_, err = a.root.flow.ConfirmExecutionOperation(ctx, command)
			if errors.Is(err, flow.ErrOperationOwnerActive) {
				return nil
			}
			return err
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

func (a *agentRuntime) releaseToolWriter(ctx context.Context, project flow.ProjectKey, source flow.PendingExecutionOperation, effect studio.ToolEffect) error {
	if !effect.LocalWriterEnded {
		return nil
	}
	owner, err := a.root.flow.ReadExecutionOperationSource(ctx, project, source.RunID, source.Operation.ID)
	if err != nil {
		return err
	}
	if released, err := a.root.flow.ExecutionOperationResourcesReleased(ctx, owner, effect.ReceiptDigest); err != nil || released {
		return err
	}
	return a.root.flow.ReleaseExecutionOperationResources(ctx, flow.ReleaseExecutionOperationResourcesCommand{Request: owner.Request, CommandID: source.Operation.ID + "-local-release", OperationID: source.Operation.ID, Key: source.Operation.Key, Receipt: effect.ReceiptDigest})
}
