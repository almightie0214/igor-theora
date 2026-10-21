package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

const designRestartMessage = "# Restart\n엔진이 재시작돼 이 요청을 이어서 처리한다. 마지막 기록 뒤의 도구 호출은 실행되지 않았거나 실행됐지만 결과가 기록되지 않았을 수 있다. 파일 쓰기·명령·초안 저장은 현재 상태를 먼저 확인한 뒤 다시 할지 정하라. 같은 사용자 요청을 끝내고 reply로 답하라."

type designContinuation struct {
	conversation *agent.Conversation
	tainted      bool
	exposed      bool
}

// The latest actual request owns the conversation; every linked run owns its
// exposure evidence, including calls removed by in-run compaction.
func (e *Engine) designContinuation(ctx context.Context, id int64) (*designContinuation, error) {
	prior := &designContinuation{}
	var runs []int64
	seen := make(map[int64]bool)
	for id != 0 {
		if seen[id] {
			return nil, fmt.Errorf("design continuation cycle at run %d", id)
		}
		seen[id] = true
		runs = append(runs, id)
		events, err := e.deps.Store.Events(ctx, id)
		if err != nil {
			return nil, err
		}
		if prior.conversation == nil {
			prior.conversation, _, err = conversationFromEvents(events)
			if err != nil {
				return nil, err
			}
		}
		for _, event := range events {
			if event.Kind != agent.ToolCall {
				continue
			}
			var call struct{ Name string }
			if err := json.Unmarshal([]byte(event.Payload), &call); err != nil {
				return nil, err
			}
			switch call.Name {
			case "reply", "save_draft", "update_card", "skill":
			default:
				prior.exposed = true
			}
		}
		id = continuedNote(events)
	}
	tainted, err := e.deps.Store.AssistantTaintedRuns(ctx, runs)
	if err != nil {
		return nil, err
	}
	for _, id := range runs {
		prior.tainted = prior.tainted || tainted[id]
	}
	if prior.conversation == nil {
		return nil, nil
	}
	return prior, nil
}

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
	if proposal := value.DraftAction; proposal != nil && (proposal.Action == "review" || proposal.Action == "register") {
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
