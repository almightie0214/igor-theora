package conversation

import (
	"context"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// name gives the conversation a short title once its first turn ended, unless the person named it. Without one
// it goes on under the start of its first message.
func (l *live) name(ctx context.Context) {
	was, first, answer, err := l.Store.Unnamed(l.c.ID)
	words, _ := l.shown(first.Body, first.Comments)
	if err == nil && answer != "" && was == store.FirstTitle(words) {
		l.Engine.mu.Lock()
		checker := l.judgeFor(l.model)
		l.Engine.mu.Unlock()
		// The turn is over: what this takes belongs to the conversation and to no turn.
		checker.Usage = func(response codex.Response) error {
			return l.Store.ConversationUsage(l.c.ID, "judge", response)
		}
		if title := checker.Title(ctx, first.Body, answer); title != "" {
			if err = l.Store.NameConversation(l.c.ID, was, title); err == nil {
				l.Listed(l.c.ID)
			}
		}
	}
	if err != nil {
		l.Report(lang.Textf("대화 제목 짓기 실패"), err)
	}
}
