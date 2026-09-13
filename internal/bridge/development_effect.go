package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The Flow reservation is held only across the concrete Git/process effect.
// Neither the DB transaction nor an admission mutex crosses the callback.
func (a *agentRuntime) withDevelopmentEffect(ctx context.Context, q flow.ExecutionRequest, repository, id string, execute func() (bool, error)) (err error) {
	for {
		acquired, reserveErr := a.root.flow.ReserveExecutionOperation(ctx, q, id, repository)
		if reserveErr != nil {
			return reserveErr
		}
		if acquired {
			break
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	settled := false
	defer func() {
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, a.root.flow.SettleExecutionOperation(persist, q, id, settled))
	}()
	settled, err = execute()
	return err
}

func structuralGateOperationSettled(ref studio.StructuralGateReference, err error) bool {
	var notStarted *studio.GateNotStartedError
	if errors.As(err, &notStarted) {
		return true
	}
	gate, readErr := studio.ReadStructuralGate(ref)
	return readErr == nil && studio.StructuralGateEffectsSettled(gate)
}
