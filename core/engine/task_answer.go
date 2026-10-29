package engine

import (
	"context"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) bindTaskAnswer(ctx context.Context, spec *agent.Spec, turn store.DesignTurn, run int64) error {
	if turn.Kind != "" && turn.Kind != "answer" {
		return nil
	}
	chat, turns, err := e.deps.Store.DesignChatSnapshot(ctx, turn.ChatID)
	if err != nil {
		return err
	}
	if chat.TaskGoalID == "" || chat.TaskID == "" {
		return nil
	}
	task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: chat.TaskGoalID, ID: chat.TaskID})
	if err != nil {
		return err
	}
	if task.Status == graph.Done || strings.HasPrefix(task.BlockedReason, "closed: ") {
		return nil
	}
	for _, input := range turns {
		if input.ID != turn.ID || input.RunID != run || input.Delivery != "running" || input.Complete() {
			continue
		}
		if _, external := untrustedInput(input.RequestID); external {
			return nil
		}
		spec.AnswerTask = func(ctx context.Context, question int64, text string) (int64, error) {
			id, err := e.deps.Store.AnswerTaskChat(ctx, turn.ChatID, turn.ID, run, question, text, e.deps.Clock.Now())
			if err == nil {
				e.Wake()
			}
			return id, err
		}
		break
	}
	return nil
}
