package conversation

import (
	"context"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Work that may outlive the turn belongs to the conversation, not to whichever turn happens to be running next.
func (l *live) backgroundJudge() judge.Checker {
	l.Engine.mu.Lock()
	checker := l.checker
	l.Engine.mu.Unlock()
	checker.Usage = func(response codex.Response) error {
		return l.Store.ConversationUsage(l.c.ID, "judge", response)
	}
	return checker
}

// name gives the conversation a short title once its first turn ended, unless the person named it. Without one
// it goes on under the start of its first message.
func (l *live) name(ctx context.Context) {
	was, first, answer, err := l.Store.Unnamed(l.c.ID)
	if err == nil && answer != "" && was == store.FirstTitle(first) {
		if title := l.backgroundJudge().Title(ctx, first, answer); title != "" {
			if err = l.Store.NameConversation(l.c.ID, was, title); err == nil {
				l.Listed(l.c.ID)
			}
		}
	}
	if err != nil {
		l.Report(lang.Errorf("대화 제목 짓기 실패"), err)
	}
}
