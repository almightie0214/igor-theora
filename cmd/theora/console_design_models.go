package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Default selection is optional display metadata, not admission validation.
func designDetailModel(detail consoleRow, project string) {
	chat := detail["chat"].(consoleRow)
	if len(chat["model"].(json.RawMessage)) != 0 {
		return
	}
	model, _, err := designInitialModel(project)
	if err != nil {
		return // Leave model null; a send still validates the initial selection.
	}
	chat["model"] = json.RawMessage(model)
}

func (c *consoleControl) designSaveModel(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	language := lang.Current()
	var in struct {
		Chat  int64              `json:"chat"`
		Model *config.RoleWindow `json:"model"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	if in.Chat < 0 || in.Model == nil {
		return nil, 400, errors.New(lang.Text(language, "chat과 model이 필요합니다"))
	}
	model, code, err := c.designModel(ctx, *in.Model)
	if err != nil {
		return nil, code, err
	}
	if in.Chat > 0 {
		if err := s.SetDesignChatModel(ctx, in.Chat, model, c.now()); err != nil {
			return designWriteError(ctx, s, in.Chat, err)
		}
	}
	if err := writeDesignModel(c.home, model); err != nil {
		return nil, 500, err
	}
	return consoleRow{"chat": in.Chat, "model": json.RawMessage(model)}, 200, nil
}

func writeDesignModel(project, model string) error {
	var window config.RoleWindow
	if err := json.Unmarshal([]byte(model), &window); err != nil {
		return err
	}
	return writeConfigJSON(settingsDir(project), "design-model.json", window.Target())
}
