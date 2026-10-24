package agent

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (l *loop) textReply(items []codex.Item) bool {
	if l.spec.Role != "designer" && l.spec.Role != "briefer" {
		return false
	}
	var texts []string
	for _, item := range items {
		if item.Kind == "message" && item.Role == "assistant" {
			texts = append(texts, item.Text)
		}
	}
	text := strings.Join(texts, "\n\n")
	if strings.TrimSpace(text) == "" {
		return false
	}
	l.result.Kind = "reply"
	l.result.Maestro = &MaestroResult{Action: "reply", Text: text}
	return true
}
