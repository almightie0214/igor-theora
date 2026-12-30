package theora

import (
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"maps"
	"slices"
	"strings"
)

func workspaceMode(mode string) string {
	switch mode {
	case "default", "ask":
		return lang.Say("묻기")
	case "auto":
		return lang.Say("자동")
	case "full":
		return lang.Say("전체 권한")
	case "plan":
		return lang.Say("계획")
	}
	return mode
}
func workspaceAnswer(answer conversation.Answer) string {
	choice := answer.Decision
	switch choice {
	case "allow_once":
		choice = lang.Say("이번만 허용")
	case "deny":
		choice = lang.Say("거부")
	case "conversation":
		choice = lang.Say("이 대화에서 허용")
	case "rule":
		choice = lang.Say("권한 규칙 저장")
	case "approve":
		choice = lang.Say("계획 승인")
	case "answer":
		choice = lang.Say("질문에 답하기")
	}
	lines := []string{choice}
	if answer.Mode != "" {
		lines = append(lines, lang.Say("권한 모드: %s", workspaceMode(answer.Mode)))
	}
	for _, question := range slices.Sorted(maps.Keys(answer.Answers)) {
		lines = append(lines, question+": "+strings.Join(answer.Answers[question], ", "))
	}
	if answer.Reason != "" {
		lines = append(lines, lang.Say("이유: %s", answer.Reason))
	}
	if len(answer.Skip) > 0 {
		lines = append(lines, lang.Say("제외할 등록 항목 (0부터): %s", fmt.Sprint(answer.Skip)))
	}
	if answer.Rule != nil {
		data, _ := json.Marshal(answer.Rule)
		lines = append(lines, lang.Say("권한 규칙: %s", data))
	}
	if len(answer.Controls) > 0 {
		lines = append(lines, lang.Say("Task 실행 설정: %s", answer.Controls))
	}
	if len(answer.Comments) > 0 {
		data, _ := json.Marshal(answer.Comments)
		lines = append(lines, lang.Say("계획 댓글: %s", data))
	}
	return strings.Join(lines, "\n")
}
