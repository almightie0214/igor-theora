package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

const designInterrupted = "이 요청은 중간에 멈췄습니다(엔진 재시작·연결 오류 등). 이미 한 일은 위 기록을 보고, 필요하면 다시 말해 주세요."

func (e *Engine) designRequest(ctx context.Context, turn store.DesignTurn) (string, error) {
	if turn.Kind != "answer" || len(turn.Answers) == 0 {
		return turn.Text, nil
	}
	deliveries, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return "", err
	}
	var source *int64
	for _, row := range deliveries {
		if row.ID == turn.ID {
			source = row.SourceTurnID
		}
	}
	for _, row := range deliveries {
		if source != nil && row.ID == *source {
			return designChoiceRequest(turn, row.Decision)
		}
	}
	return "", fmt.Errorf("answer turn %d has no source question", turn.ID)
}

func designChoiceRequest(turn store.DesignTurn, raw json.RawMessage) (string, error) {
	choice, err := agent.ParseDesignChoice(raw)
	if err != nil {
		return "", fmt.Errorf("read answer question: %w", err)
	}
	var answers []store.DesignAnswer
	if err := json.Unmarshal(turn.Answers, &answers); err != nil {
		return "", fmt.Errorf("read turn answers: %w", err)
	}
	if len(answers) != len(choice.Questions) {
		return "", errors.New("turn answers do not match question count")
	}
	var out strings.Builder
	out.WriteString("# 사용자가 답한 질문과 고른 선택지\n설계자가 쓴 질문과 사용자가 고른 선택지다. 사용자는 이것을 읽고 골랐다.\n")
	for i, question := range choice.Questions {
		answer := answers[i]
		selected := ""
		for _, option := range question.Options {
			if option.ID != answer.OptionID {
				continue
			}
			selected = "고른 선택지: " + option.Label
			if option.Description != "" {
				selected += " — " + option.Description
			}
		}
		if selected == "" {
			return "", errors.New("turn answer option is absent from question")
		}
		fmt.Fprintf(&out, "\n## %s\n%s\n%s\n", question.Title, question.Description, selected)
		if answer.Text != "" {
			fmt.Fprintf(&out, "덧붙인 글: %s\n", answer.Text)
		}
	}
	if choice.Kind == "register" && answers[0].OptionID == "go" {
		out.WriteString("\n이 답으로 Goal을 이미 등록했다. 다시 등록하지 않는다.\n")
	}
	fmt.Fprintf(&out, "\n# 사용자 답\n%s", turn.Text)
	return out.String(), nil
}

func untrustedInput(requestID string) (string, bool) {
	for _, kind := range []string{"handover", "forward", "carried"} {
		if strings.HasPrefix(requestID, kind+":") {
			return kind, true
		}
	}
	return "", false
}

// Compaction owns the conversation budget.
func designContextTurns(turns []store.DesignTurn, id int64) []store.DesignTurn {
	var blocks []store.DesignTurn
	for _, turn := range turns {
		if turn.ID != id && turn.Complete() && turn.CompactedAt.IsZero() {
			blocks = append(blocks, turn)
		}
	}
	return blocks
}

func designTurnBlock(turn store.DesignTurn, name string) string {
	if turn.Kind == "task_question" {
		return taskQuestionBlock(turn.TaskQuestionTask, turn.TaskQuestionSeq, turn.Answer)
	}
	block := fmt.Sprintf("\n사용자: %s\n", turn.Text)
	for _, file := range turn.Attachments {
		block += "첨부: " + file.Name + "\n"
	}
	if turn.Answer != "" {
		block += name + ": " + turn.Answer + "\n"
	}
	if len(turn.Decision) != 0 {
		block += "결정 카드: " + string(turn.Decision) + "\n"
	}
	return block
}

func designChatConversation(turns []store.DesignTurn, id int64, name string) string {
	kept := designContextTurns(turns, id)
	prefix := ""
	var blocks, missed []string
	for _, turn := range kept {
		if turn.Answer == "" && turn.Error != "" {
			line := fmt.Sprintf("- %s: %s\n", turn.CreatedAt.Format(time.RFC3339), turn.Text)
			if len(turn.Attachments) > 0 {
				line = strings.TrimSuffix(line, "\n") + fmt.Sprintf(" (첨부 %d개는 다시 보내지 않았다)\n", len(turn.Attachments))
			}
			missed = append(missed, line)
			continue
		}
		blocks = append(blocks, designTurnBlock(turn, name))
	}
	if len(missed) > 0 {
		prefix += "## 답하지 못한 메시지\n" + strings.Join(missed, "")
	}
	return prefix + strings.Join(blocks, "")
}

// designTurns drops admission metadata so packet history uses the chat order.
func designTurns(turns []store.DesignDelivery) []store.DesignTurn {
	out := make([]store.DesignTurn, len(turns))
	for i, turn := range turns {
		out[i] = turn.DesignTurn
	}
	return out
}
