package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDesignDrafts(ctx context.Context, s *store.Store, chat int64) ([]consoleRow, error) {
	drafts, err := s.DesignDrafts(ctx, chat)
	if err != nil {
		return nil, err
	}
	ready, err := s.DesignReady(ctx)
	if err != nil {
		return nil, err
	}
	readyRevisions := map[string]int64{}
	for _, draft := range ready {
		if draft.ChatID == chat {
			readyRevisions[draft.ID] = draft.Revision
		}
	}
	rows := []consoleRow{}
	for _, draft := range drafts {
		var body any
		if err := json.Unmarshal(draft.Body, &body); err != nil {
			return nil, err
		}
		rows = append(rows, consoleRow{"id": draft.ID, "title": draft.Title, "revision": draft.Revision, "goal_id": draft.GoalID, "body": body, "ready": readyRevisions[draft.ID] == draft.Revision})
	}
	return rows, err
}

func (c *consoleControl) designChange(ctx context.Context, route string, data []byte, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Chat int64 `json:"chat"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Chat <= 0 {
		return nil, 400, errors.New(lang.Text(lang.Current(), "chat? ???? ???"))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if route == "/design/compact" || route == "/design/reset" {
		return c.designContextChange(ctx, route, input.Chat, s, target)
	}
	if err := s.DeleteDesignChat(ctx, input.Chat); err != nil {
		return designWriteError(ctx, s, input.Chat, err)
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": input.Chat}, 200, nil
}

func (c *consoleControl) designContextChange(ctx context.Context, route string, chat int64, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	var turn int64
	var err error
	if route == "/design/compact" {
		turn, err = s.RequestDesignCompact(ctx, chat, c.now())
	} else {
		err = s.ResetDesignChat(ctx, chat, c.now())
	}
	if err != nil {
		return designWriteError(ctx, s, chat, err)
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": chat, "turn": turn}, 200, nil
}
