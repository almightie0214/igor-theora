package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/store"
)

func designDetailModel(detail consoleRow, project string) (error, int) {
	chat := detail["chat"].(consoleRow)
	if len(chat["model"].(json.RawMessage)) != 0 {
		return nil, 200
	}
	model, code, err := designInitialModel(project)
	if err == nil {
		chat["model"] = json.RawMessage(model)
	}
	return err, code
}

func (c *consoleControl) designSaveModel(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var in struct {
		Chat  int64           `json:"chat"`
		Model json.RawMessage `json:"model"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	if in.Chat <= 0 || in.Model == nil {
		return nil, 400, errors.New("chat과 model이 필요합니다")
	}
	model, code, err := c.designInputModel(ctx, in.Model, s, in.Chat)
	if err != nil {
		return nil, code, err
	}
	if err := s.SetDesignChatModel(ctx, in.Chat, model, c.now()); err != nil {
		return designWriteError(ctx, s, in.Chat, err)
	}
	return consoleRow{"chat": in.Chat, "model": json.RawMessage(model)}, 200, nil
}
