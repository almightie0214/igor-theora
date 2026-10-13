package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Only confirmation-shaped input is intercepted. The store checks exact text
// against the latest eligible proposal; ordinary conversation still goes to design.
func designConfirmationInput(text string) bool {
	parts := strings.Fields(strings.TrimSpace(text))
	var revision string
	switch {
	case len(parts) == 3 && parts[0] == "등록":
		revision = parts[2]
	case len(parts) == 2 && parts[0] == "초안삭제":
		revision = parts[1]
	default:
		return false
	}
	return strings.HasPrefix(revision, "r") && len(revision) > 1 && strings.Trim(revision[1:], "0123456789") == ""
}

func (c *consoleControl) beginDesignDecision(ctx context.Context, s *store.Store, chat int64, input store.DesignTurnInput) (store.DesignDecision, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.designRegistering[chat] {
		return store.DesignDecision{}, store.ErrDesignRegistering
	}
	decision, err := s.BeginDesignDecision(ctx, chat, input, c.now())
	if errors.Is(err, store.ErrDesignRegistering) {
		err = s.CancelDesignRegistration(ctx, chat)
		if err == nil {
			decision, err = s.BeginDesignDecision(ctx, chat, input, c.now())
		}
	}
	if err == nil && decision.Action == "register" {
		if c.designRegistering == nil {
			c.designRegistering = make(map[int64]bool)
		}
		c.designRegistering[chat] = true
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
	if decision.Action == "delete" {
		c.wakeSettings(c.wake)
		return consoleRow{"chat": chat, "turn": decision.TurnID}, 200, nil
	}
	result, code, err := c.completeDesignRegistration(ctx, s, chat, decision.TurnID, decision.Card)
	if err == nil {
		result["chat"], result["turn"] = chat, decision.TurnID
	}
	return result, code, err
}

// Both the button and chat confirmation use the same registration body. A chat
// decision also persists its final answer atomically with the registration marker.
func (c *consoleControl) completeDesignRegistration(ctx context.Context, s *store.Store, chat, turn int64, card []byte) (consoleRow, int, error) {
	defer func() { c.mu.Lock(); delete(c.designRegistering, chat); c.mu.Unlock() }()
	result, code, err := c.goal(ctx, card, s)
	var exists *goalExistsError
	if errors.As(err, &exists) {
		err = fmt.Errorf("이미 같은 id의 Goal %s가 있습니다. Goal 화면에서 확인하세요.", exists.id)
	}
	// Complete the durable marker even if the HTTP client has disconnected.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	goalID, answer := "", ""
	if err != nil {
		answer = "Goal을 등록하지 못했습니다: " + err.Error() + " 새 제안을 요청하세요. 자동으로 다시 등록하지 않습니다."
	} else {
		var goal struct {
			ID string `json:"id"`
		}
		if parseErr := json.Unmarshal(card, &goal); parseErr != nil {
			return nil, 500, parseErr
		}
		goalID = goal.ID
		result["goal"] = goalID
		answer = fmt.Sprintf("Goal %s를 등록했습니다. [Goal 확인](/projects).", goalID)
		if warning, _ := result["warning"].(string); warning != "" {
			answer += " issue 경고로 대기합니다: " + warning
		} else {
			answer += " main에 설계를 발행한 뒤 Task를 시작합니다."
		}
	}
	if writeErr := c.finishDesignRegistration(finish, s, chat, turn, goalID, answer); writeErr != nil {
		return nil, 500, errors.Join(err, writeErr)
	}
	return result, code, err
}

func (c *consoleControl) finishDesignRegistration(ctx context.Context, s *store.Store, chat, turn int64, goalID, answer string) error {
	if turn != 0 {
		if err := s.FinishDesignDecision(ctx, chat, turn, goalID, answer, c.now()); err != nil {
			return err
		}
		c.wakeSettings(c.wake)
		c.signals.publish(1)
		return nil
	}
	if goalID == "" {
		return s.CancelDesignRegistration(ctx, chat)
	}
	return s.FinishDesignRegistration(ctx, chat, goalID, c.now())
}
