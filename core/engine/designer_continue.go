package engine

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) designBoundary(turn int64) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		return e.deps.Store.DesignSteerPending(ctx, turn)
	}
}

func designSteeredResult() *agent.MaestroResult {
	return &agent.MaestroResult{Action: "steered"}
}

// publishDesignTurn checks again after agent completion. Designer replies also
// repeat this check in their final writer transaction, including decision writes.
func (e *Engine) publishDesignTurn(ctx context.Context, turn store.DesignTurn, run int64, result any, meta store.DesignTurnMeta) error {
	steer, err := e.deps.Store.DesignSteerPending(ctx, turn.ID)
	if err != nil {
		return err
	}
	value, _ := result.(*agent.MaestroResult)
	if steer || (value != nil && value.Action == "steered") {
		meta.Decision = nil
		meta.Notice = store.DesignSteeredText
		return e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, run, "", meta, e.deps.Clock.Now(), nil)
	}
	if turn.Kind == "review" {
		return e.finishDesignReview(ctx, turn, run, result, meta, nil)
	}
	var next *store.DesignTurnNext
	if proposal := value.DraftAction; proposal != nil && proposal.Action == "register" {
		next = &store.DesignTurnNext{Kind: "review", Text: fmt.Sprintf("설계 리뷰 · %s r%d", proposal.Goal, proposal.Revision)}
	}
	return e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, run, value.Text, meta, e.deps.Clock.Now(), next)
}

// Walk durable execution links, not creation ids. Follow-up review results have
// explicit sources; they may accompany a revise but never supply its conversation.
func designHistory(turns []store.DesignDelivery, id int64) []store.DesignTurn {
	byID := make(map[int64]store.DesignDelivery, len(turns))
	for _, row := range turns {
		byID[row.ID] = row
	}
	var backwards []store.DesignTurn
	seen := make(map[int64]bool)
	for row := byID[id]; row.ID != 0 && !seen[row.ID]; {
		seen[row.ID] = true
		if row.ID != id {
			backwards = append(backwards, row.DesignTurn)
		}
		if row.Kind == "revise" && row.SourceTurnID != nil {
			if review := byID[*row.SourceTurnID]; review.Kind == "review" && review.RunID > 0 {
				backwards = append(backwards, review.DesignTurn)
			}
		}
		if row.PreviousTurnID == nil {
			break
		}
		row = byID[*row.PreviousTurnID]
	}
	for i, j := 0, len(backwards)-1; i < j; i, j = i+1, j-1 {
		backwards[i], backwards[j] = backwards[j], backwards[i]
	}
	return backwards
}
