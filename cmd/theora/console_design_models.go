package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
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
	var in struct {
		Chat  int64           `json:"chat"`
		Model json.RawMessage `json:"model"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	if in.Chat < 0 || in.Model == nil {
		return nil, 400, errors.New("chat과 model이 필요합니다")
	}
	model, code, err := c.designInputModel(ctx, in.Model, s, in.Chat)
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
	path := settingsFileIn(project, "design-model.json")
	file, err := os.CreateTemp(filepath.Dir(path), "design-model-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return err
	}
	if err := json.NewEncoder(file).Encode(window.Target()); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
