package agent

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

func assistantText(items []codex.Item) string {
	var texts []string
	for _, item := range items {
		if item.Kind == "message" && item.Role == "assistant" {
			texts = append(texts, item.Text)
		}
	}
	return strings.Join(texts, "\n\n")
}

func (l *loop) textReply(items []codex.Item) bool {
	if l.spec.Role != "designer" {
		return false
	}
	text := assistantText(items)
	if strings.TrimSpace(text) == "" {
		return false
	}
	l.result.Kind = "reply"
	l.result.Reply = &ReplyResult{Action: "reply", Text: text}
	return true
}

// A person reads everything the designer writes: text beside the accepted reply call
// opens the answer, text of earlier responses is kept in order as what was said on the way.
// ponytail: text beside a rejected reply call counts as said, not as the answer's opening.
func (l *loop) keepSaid(items []codex.Item, done bool, err error) {
	if l.spec.Role != "designer" || err != nil {
		return
	}
	text := assistantText(items)
	// CLI message text is the decoded call envelope, not commentary for the person.
	if l.lastSent.Agent && l.responseCalls > 0 {
		text = ""
	}
	if !done {
		if strings.TrimSpace(text) != "" {
			l.said = append(l.said, text)
		}
		return
	}
	reply := l.result.Reply
	if l.result.Kind != "reply" || reply == nil {
		return
	}
	// Without a call the text already is the reply.
	if l.responseCalls > 0 && strings.TrimSpace(text) != "" {
		reply.Text = text + "\n\n" + reply.Text
	}
	reply.Said = l.said
}
