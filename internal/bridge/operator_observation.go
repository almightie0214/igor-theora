package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (h *OperatorCommands) observeCommand(ctx context.Context, c operatorCommand) (any, error) {
	switch c.Action {
	case "observe":
		return h.store.ObserveCodex(ctx, c.Account)
	case "configure":
		command := studio.OperatorAccountCommand{Command: "operator-" + h.namespace + "-" + c.RequestID, ID: c.Account, ExpectedRevision: c.Revision}
		return h.store.ConfigureOAuthOperations(ctx, command, c.Concurrency, c.Priority)
	default:
		a, err := h.store.Account(ctx, c.Account)
		if err != nil {
			return nil, err
		}
		if a.Revision != c.Revision {
			return nil, studio.ErrConflict
		}
		_, err = h.store.PrepareCodexGrant(ctx, a, true)
		if err != nil {
			return nil, err
		}
		return h.store.OperatorAccounts(ctx)
	}
}
