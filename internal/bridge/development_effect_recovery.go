package bridge

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Reconcile completed native receipts before Flow considers a new claim. This
// path is settlement-only: it neither transfers a Run nor creates Studio work.
func (a *agentRuntime) reconcilePendingToolOperations(ctx context.Context, project flow.ProjectKey) error {
	pending, err := a.root.flow.PendingToolOperations(ctx, project)
	if err != nil {
		return err
	}
	for _, source := range pending {
		if source.Operation.ID == "seal-submission" || source.Operation.ID == "finalize" {
			if err = a.reconcileDevelopmentOperation(ctx, project, source); err != nil {
				return err
			}
			continue
		}
		m, err := a.store.NodeRunManifest(ctx, string(project), source.RunID)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Join(studio.ErrConflict, err)
		}
		if err != nil {
			return err
		}
		if err = a.reconcileToolOperation(ctx, project, source, m); err != nil {
			return err
		}
	}
	return nil
}

func (a *agentRuntime) reconcileDevelopmentOperation(ctx context.Context, project flow.ProjectKey, source flow.PendingToolOperation) error {
	var digest [32]byte
	var found bool
	var err error
	if source.Operation.ID == "seal-submission" {
		digest, found, err = a.store.ReconcileImplementationSubmission(ctx, source.RunID)
	} else {
		digest, found, err = a.store.ReconcileImplementationFinalization(ctx, source.RunID)
	}
	if err != nil || !found {
		return err
	}
	command := flow.ConfirmToolOperationCommand{Project: project, CommandID: source.Operation.ID + "-" + source.RunID + "-confirm", RunID: source.RunID, Operation: source.Operation, Receipt: digest}
	_, err = a.root.flow.ConfirmToolOperation(ctx, command)
	return err
}

func (a *agentRuntime) reconcileToolOperation(ctx context.Context, project flow.ProjectKey, source flow.PendingToolOperation, m studio.RunManifest) error {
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
				return nil
			}
			command := flow.ConfirmToolOperationCommand{Project: project, CommandID: source.Operation.ID + "-confirm", RunID: source.RunID, Operation: source.Operation, Receipt: effect.ReceiptDigest}
			_, err = a.root.flow.ConfirmToolOperation(ctx, command)
			return err
		}
		if len(effects) < 100 {
			digest, err := a.store.AbsentToolEffectDigest(ctx, m.Admission.Lane, m.ID, kind, call)
			if err != nil {
				return err
			}
			command := flow.ConfirmToolOperationCommand{Project: project, CommandID: source.Operation.ID + "-not-started", RunID: source.RunID, Operation: source.Operation, Receipt: digest, NotStarted: true}
			_, err = a.root.flow.ConfirmToolOperation(ctx, command)
			if errors.Is(err, flow.ErrOperationOwnerActive) {
				return nil
			}
			return err
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}
