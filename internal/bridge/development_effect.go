package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The Flow reservation is held only across the concrete Git/process effect.
// Neither the DB transaction nor an admission mutex crosses the callback.
func (a *agentRuntime) withDevelopmentEffect(ctx context.Context, q flow.ExecutionRequest, repository, id string, execute func() (bool, error)) (err error) {
	if err := waitDevelopmentEffect(ctx, func() error {
		acquired, err := a.root.flow.ReserveExecutionOperation(ctx, q, id, repository)
		if err == nil && !acquired {
			return flow.ErrOperationContended
		}
		return err
	}); err != nil {
		return err
	}
	settled := true
	returned := false
	defer func() {
		if errors.Is(err, nativeprocess.ErrCleanupIncomplete) || !settled && !returned {
			return
		}
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, a.root.flow.SettleExecutionOperation(persist, q, id, settled))
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.root.flow.ValidateExecutionOperation(ctx, q, id, repository); err != nil {
		return err
	}
	settled = false
	settled, err = execute()
	returned = true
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

// Each observation releases its owner transaction and admission lock before
// waiting. Cancellation never converts a protected or stale owner into a retry.
func waitDevelopmentEffect(ctx context.Context, observe func() error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := observe()
		if errors.Is(err, flow.ErrOperationProtected) || !errors.Is(err, flow.ErrOperationContended) {
			return err
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Recovery holds the original operation only across its authenticated native
// reconciliation. The immutable old result never becomes a new execution claim.
func (a *agentRuntime) withDevelopmentRecovery(ctx context.Context, source flow.ExecutionOperationSource, execute func() error) (err error) {
	if err = a.root.flow.BeginExecutionOperationRecovery(ctx, source, source.Request.Resources); err != nil {
		return err
	}
	returned := false
	defer func() {
		if !returned || errors.Is(err, nativeprocess.ErrCleanupIncomplete) {
			return
		}
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, a.root.flow.EndExecutionOperationRecovery(persist, source))
	}()
	err = execute()
	returned = true
	return err
}
