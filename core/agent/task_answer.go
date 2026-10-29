package agent

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func taskAnswerSchema() codex.ToolSpec {
	return toolSchema("answer_task", "사람이 확정한 답을 이 Task의 기존 입력 큐에 접수하고 대화를 계속한다. question은 화면 턴 id가 아닌 정본 human_question seq다. 접수는 구현 반영이나 Task 성공을 뜻하지 않는다.", "question text", map[string]any{
		"question": map[string]any{"type": "integer", "minimum": 1},
		"text":     field("string"),
	})
}

func (l *loop) answerTask(ctx context.Context, call codex.Item) (string, error) {
	if l.spec.Role != "designer" || l.spec.AnswerTask == nil {
		return "tool_error: " + lang.Text(lang.Current(), "이 대화에서는 Task 답을 접수할 수 없습니다"), nil
	}
	var args struct {
		Question int64  `json:"question"`
		Text     string `json:"text"`
	}
	if err := decodeArguments(call.Arguments, &args); err != nil || !utf8.ValidString(call.Arguments) || args.Question <= 0 || strings.TrimSpace(args.Text) == "" {
		return "tool_error: " + lang.Text(lang.Current(), "양의 정본 질문 seq와 공백 아닌 UTF-8 답을 입력하세요"), nil
	}
	id, err := l.spec.AnswerTask(ctx, args.Question, args.Text)
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		return "tool_error: " + err.Error(), nil
	}
	return fmt.Sprintf(lang.Text(lang.Current(), "Task 답을 입력 %d로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다."), id), nil
}
