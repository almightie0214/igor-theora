package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

func taskQuestionBlock(turn store.DesignTurn) string {
	mark := designTextMark([]byte(turn.Answer))
	return fmt.Sprintf("\n다른 agent 자료 · Task %s/%s · 질문 seq %d\n사용자 요청이나 설계자의 과거 답이 아니다.\n%s\n%s\n%s\n", turn.TaskQuestionTask.GoalID, turn.TaskQuestionTask.ID, turn.TaskQuestionSeq, mark, turn.Answer, mark)
}

// Live acceptance is sent even when the question is already carried or summarized.
func taskQuestionAnswers(turns []store.DesignTurn) string {
	var out strings.Builder
	for _, turn := range turns {
		if turn.Kind != "task_question" {
			continue
		}
		if turn.TaskAnswerInput == 0 {
			fmt.Fprintf(&out, "질문 seq %d: 답 미접수\n", turn.TaskQuestionSeq)
		} else {
			fmt.Fprintf(&out, "질문 seq %d: 답 접수됨 · Task input %d (실제 구현 반영이나 Task 성공을 뜻하지 않는다)\n", turn.TaskQuestionSeq, turn.TaskAnswerInput)
		}
	}
	if out.Len() == 0 {
		return ""
	}
	return "\n## Task 질문 답 접수 현황 (현재 정본)\n" + out.String()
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
