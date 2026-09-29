package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Reconcile the exact durable receipt before the loop chooses its next Tool;
// direct dispatch has no session wake on which local release could depend.
func (a *agentRuntime) withNativeToolEffect(ctx context.Context, q flow.ExecutionRequest, key, id string, execute func() (bool, error)) error {
	entered, settled := false, false
	err := a.withDevelopmentEffect(ctx, q, key, id, func() (bool, error) {
		entered = true
		var err error
		settled, err = execute()
		return settled, err
	})
	if !entered || settled {
		return toolResourceError(err)
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	m, readErr := a.store.WorkExecutionManifest(persist, string(q.Project), q.RunID)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	pending := flow.PendingExecutionOperation{RunID: q.RunID, Operation: flow.ExecutionOperation{ID: id, Key: key}}
	return errors.Join(err, a.reconcileToolOperation(persist, q.Project, pending, m))
}

func toolResourceError(err error) error {
	if errors.Is(err, flow.ErrOperationProtected) {
		return errors.Join(studio.ErrToolResourceProtected, err)
	}
	return err
}
