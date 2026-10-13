package engine

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) designStopped(ctx context.Context, chat, turn int64) (bool, error) {
	_, turns, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil {
		return false, err
	}
	for _, row := range turns {
		if row.ID == turn {
			return row.Error == store.DesignTurnStopped, nil
		}
	}
	return false, errors.New("design turn missing from chat")
}

// Tick owns the job; only its provider context is cancelled by a turn stop.
func (e *Engine) stopDesigner(ctx context.Context) error {
	if e.designer == nil {
		return nil
	}
	stopped, err := e.designStopped(ctx, e.designer.chatID, e.designer.turnID)
	if stopped {
		e.designer.cancel()
	}
	return err
}

func (e *Engine) linkDesigner(ctx context.Context, a *attemptState, turn int64) (bool, error) {
	err := e.deps.Store.SetDesignTurnRun(ctx, turn, a.runID)
	if err == nil {
		return true, nil
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	closeErr := e.closeStage(writeCtx, a, &agent.RunError{Failure: string(graph.Interrupted), Cause: err}, "")
	if errors.Is(err, store.ErrDesignTurnNotPending) {
		err = nil
	}
	return false, errors.Join(err, closeErr)
}
