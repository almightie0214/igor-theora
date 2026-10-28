package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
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

// Reset clears model context, not the Task's unanswered questions. A checkpoint
// already represents folded material; only a reset needs the original display again.
func (e *Engine) taskChatContext(ctx context.Context, run int64, a *agent.Assistant, chat store.DesignChat, turns []store.DesignTurn, current int64) ([]store.DesignTurn, error) {
	if chat.TaskGoalID != "" && chat.TaskID != "" && chat.Checkpoint == "" {
		questions, err := e.deps.Store.HumanQuestions(ctx, graph.TaskRef{GoalID: chat.TaskGoalID, ID: chat.TaskID})
		if err != nil {
			return nil, err
		}
		pending := make(map[int64]bool, len(questions))
		for _, question := range questions {
			pending[question.Seq] = true
		}
		turns = append([]store.DesignTurn(nil), turns...)
		for i, turn := range turns {
			if turn.Kind == "task_question" && pending[turn.TaskQuestionSeq] {
				// Only this packet's copy is unmarked; stored reset marks stay intact.
				turns[i].CompactedAt = time.Time{}
			}
		}
	}
	kept := assistantContextTurns(turns, current)
	if taskQuestionsInContext(kept) {
		a.Tainted = true
		if err := e.writeNote(ctx, run, map[string]any{"assistant_taint": "task_question"}); err != nil {
			return nil, err
		}
	}
	return kept, nil
}
