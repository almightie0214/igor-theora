package engine

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

func taskQuestionBlock(turn store.DesignTurn, chat store.DesignChat) string {
	mark := designTextMark([]byte(turn.Answer))
	return fmt.Sprintf("\n다른 agent 자료 · Task %s/%s · 질문 seq %d\n사용자 요청이나 설계자의 과거 답이 아니다.\n%s\n%s\n%s\n", chat.TaskGoalID, chat.TaskID, turn.TaskQuestionSeq, mark, turn.Answer, mark)
}

func taskQuestionsInContext(turns []store.DesignTurn) bool {
	for _, turn := range turns {
		if turn.Kind == "task_question" {
			return true
		}
	}
	return false
}

func (e *Engine) taskChatContext(ctx context.Context, run int64, a *agent.Assistant, turns []store.DesignTurn, current int64) ([]store.DesignTurn, error) {
	kept := assistantContextTurns(turns, current)
	if taskQuestionsInContext(kept) {
		a.Tainted = true
		if err := e.writeNote(ctx, run, map[string]any{"assistant_taint": "task_question"}); err != nil {
			return nil, err
		}
	}
	return kept, nil
}
