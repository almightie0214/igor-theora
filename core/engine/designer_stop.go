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
	var errs error
	for _, j := range e.designers {
		stopped, err := e.designStopped(ctx, j.chatID, j.turnID)
		if stopped {
			j.cancel()
		}
		errs = errors.Join(errs, err)
	}
	return errs
}

func (e *Engine) collectDesigners() error {
	var errs error
	for chat, slot := range e.designers {
		errs = errors.Join(errs, collectBackground(&slot))
		if slot == nil {
			delete(e.designers, chat)
		}
	}
	return errs
}

func (e *Engine) linkDesigner(ctx context.Context, a *attemptState, turn store.DesignDelivery) (bool, error) {
	_, err := e.deps.Store.ClaimDesignQueue(ctx, turn.ChatID, turn.ID, turn.EditVersion, a.runID, e.deps.Clock.Now())
	if err == nil {
		return true, nil
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	closeErr := e.closeStage(writeCtx, a, &agent.RunError{Failure: string(graph.Interrupted), Cause: err}, "")
	if errors.Is(err, store.ErrDesignQueueChanged) || errors.Is(err, store.ErrDesignChatRegistered) || errors.Is(err, store.ErrDesignRegistering) {
		err = nil
	}
	return false, errors.Join(err, closeErr)
}
