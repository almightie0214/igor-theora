package main

import (
	"context"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

// Only deletion confirmations are intercepted; registration is conversation.
func designConfirmationInput(text string) bool {
	parts := strings.Fields(strings.TrimSpace(text))
	if len(parts) != 2 || parts[0] != "초안삭제" {
		return false
	}
	revision := parts[1]
	return strings.HasPrefix(revision, "r") && len(revision) > 1 && strings.Trim(revision[1:], "0123456789") == ""
}

func (c *consoleControl) beginDesignDecision(ctx context.Context, s *store.Store, chat int64, input store.DesignTurnInput) (store.DesignDecision, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	decision, err := s.BeginDesignDecision(ctx, chat, input, c.now())
	if errors.Is(err, store.ErrDesignRegistering) {
		err = s.CancelDesignRegistration(ctx, chat)
		if err == nil {
			decision, err = s.BeginDesignDecision(ctx, chat, input, c.now())
		}
	}
	return decision, err
}

func (c *consoleControl) designDecision(ctx context.Context, s *store.Store, chat int64, input store.DesignTurnInput) (consoleRow, int, error) {
	if chat == 0 {
		if len(input.Attachments) != 0 {
			return nil, 400, errors.New("확인에는 첨부를 넣을 수 없습니다")
		}
		return designWriteError(ctx, s, chat, store.ErrDesignProposalAbsent)
	}
	decision, err := c.beginDesignDecision(ctx, s, chat, input)
	if err != nil {
		return designWriteError(ctx, s, chat, err)
	}
	c.wakeSettings(c.wake)
	return consoleRow{"chat": chat, "turn": decision.TurnID}, 200, nil
}
