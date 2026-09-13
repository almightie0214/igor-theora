package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// A completed native receipt may have committed immediately before Bridge lost
// the Flow settlement response. Reconcile that receipt before resumed model/Tool
// dispatch; unknown or missing receipts confer no release or replay authority.
func (s *developmentSession) reconcileProcessOperations(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest) error {
	operations, err := s.rt.root.flow.PendingExecutionOperations(ctx, q)
	if err != nil || len(operations) == 0 {
		return err
	}
	for cursor := ""; ; {
		effects, err := s.rt.agents.store.ToolEffects(ctx, m.Admission.Lane, m.ID, cursor, 100)
		if err != nil {
			return err
		}
		if err = s.confirmProcessEffects(ctx, q, m, operations, effects); err != nil {
			return err
		}
		if len(effects) < 100 {
			return nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

func (s *developmentSession) confirmProcessEffects(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, operations []flow.ExecutionOperation, effects []studio.ToolEffect) error {
	for _, effect := range effects {
		if effect.Kind != "process" || effect.Status != studio.ToolSucceeded && effect.Status != studio.ToolFailed {
			continue
		}
		id := "process-" + string(m.ID) + "-" + effect.Call
		for _, operation := range operations {
			if operation.ID != id {
				continue
			}
			if err := s.rt.root.flow.ConfirmProcessOperation(ctx, q, operation, effect.ReceiptDigest); err != nil {
				return err
			}
		}
	}
	return nil
}
