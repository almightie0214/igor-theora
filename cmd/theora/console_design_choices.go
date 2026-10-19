package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func (c *consoleControl) designInputModel(ctx context.Context, raw json.RawMessage, s *store.Store, chat int64) (string, int, error) {
	if raw != nil {
		var role config.Role
		if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
			return "", 400, errors.New("model은 객체여야 합니다")
		}
		if err := decodeConsole(raw, &role); err != nil {
			return "", 400, err
		}
		return c.designModel(ctx, role)
	}
	if chat > 0 {
		room, _, err := s.DesignChat(ctx, chat)
		if err != nil {
			return "", consoleErrorCode(err), err
		}
		if room.Model != "" {
			return room.Model, 200, nil
		}
	}
	return designInitialModel(c.project)
}

func designInitialModel(project string) (string, int, error) {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return "", 500, err
	}
	role := cfg.Roles.Reviewer.Entries()[0]
	role.Fallback = nil
	role, err = designRoleWindows(role, cfg.Models)
	if err != nil {
		return "", 400, err
	}
	data, err := json.Marshal(role)
	return string(data), 200, err
}

func designRoleWindows(role config.Role, models config.Models) (config.Role, error) {
	window, _, err := config.ResolveContextTokens("reviewer", role, consoleSavedCatalog(models, role.Provider))
	role.ContextTokens = window
	return role, err
}

func (c *consoleControl) designChoiceAnswer(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var in struct {
		designInput
		Source int64  `json:"source_turn_id"`
		Option string `json:"option_id"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	input, err := in.turnInput(true)
	if err != nil {
		return nil, 400, err
	}
	if in.Chat <= 0 || in.Source <= 0 || len(in.Attachments) != 0 || (in.Mode != "" && in.Mode != "send") || (in.Option == "" && strings.TrimSpace(in.Text) == "") || (in.Option != "" && in.Text != "") {
		return nil, 400, errors.New("질문 답은 chat, source_turn_id와 option_id 또는 text 하나만 필요합니다")
	}
	prior, err := s.FindDesignRequest(ctx, in.Chat, in.Source, in.Option, input)
	if !errors.Is(err, sql.ErrNoRows) {
		return c.designDeliveryResult(ctx, s, in.Chat, prior, err)
	}
	if code, err := designChoiceOption(ctx, s, in.Chat, in.Source, in.Option); err != nil {
		return nil, code, err
	}
	var code int
	input.Model, code, err = c.designInputModel(ctx, in.Model, s, in.Chat)
	if err != nil {
		return nil, code, err
	}
	d, err := s.AnswerDesignChoice(ctx, in.Chat, in.Source, in.Option, input, c.now())
	return c.designDeliveryResult(ctx, s, in.Chat, d, err)
}

func designChoiceOption(ctx context.Context, s *store.Store, chat, source int64, option string) (int, error) {
	state, turns, err := s.DesignChat(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return 404, err
	}
	if err != nil {
		return 500, err
	}
	if state.PendingChoiceID != source {
		return 409, store.ErrDesignChoiceStale
	}
	for _, turn := range turns {
		if turn.ID != source || len(turn.Decision) == 0 {
			continue
		}
		if option == "" {
			return 200, nil
		}
		var card struct {
			Options []struct {
				ID string `json:"id"`
			} `json:"options"`
		}
		if err := json.Unmarshal(turn.Decision, &card); err != nil {
			return 500, err
		}
		for _, item := range card.Options {
			if item.ID == option {
				return 200, nil
			}
		}
		return 400, errors.New("option_id가 질문에 없습니다")
	}
	return 409, store.ErrDesignChoiceStale
}
