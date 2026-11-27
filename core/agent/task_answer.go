package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
)

type TaskAnswer struct {
	Question int64  `json:"question"`
	Text     string `json:"text"`
}

func taskAnswersSchema() map[string]any {
	answers := array(object("question text", map[string]any{
		"question": map[string]any{"type": "integer", "minimum": 1},
		"text": map[string]any{
			"type":        "string",
			"description": "Designer interpretation of the human's answer; the engine links the human's original chat turns separately. Do not add decisions the human did not make; mark unstated matters as undecided.",
		},
	}))
	answers["minItems"] = 1
	return answers
}

func parseTaskAnswers(raw json.RawMessage, enabled bool, validUTF8 bool, hasFollowup bool) ([]TaskAnswer, error) {
	if !enabled {
		return nil, errors.New(lang.Text(lang.Current(), "이 대화에서는 Task 답을 접수할 수 없습니다"))
	}
	if hasFollowup {
		return nil, errors.New("카드를 열거나 검토·등록을 제안하는 답글은 Task 답을 접수할 수 없다. 물을 것이 남았으면 접수 없이 묻고, 결론이 났으면 카드·제안 없이 접수한다")
	}
	var answers []TaskAnswer
	invalid := errors.New(lang.Text(lang.Current(), "양의 정본 질문 seq와 공백 아닌 UTF-8 답을 입력하세요"))
	if err := decodeArguments(string(raw), &answers); err != nil || !validUTF8 || len(answers) == 0 {
		return nil, invalid
	}
	seen := make(map[int64]bool, len(answers))
	for _, answer := range answers {
		if answer.Question <= 0 || strings.TrimSpace(answer.Text) == "" || !utf8.ValidString(answer.Text) || seen[answer.Question] {
			return nil, invalid
		}
		seen[answer.Question] = true
	}
	return answers, nil
}
