package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// Snapshots are objects even when a configured role is a fallback chain.
type designModelFields config.Role

func (c *consoleControl) designInputModel(ctx context.Context, raw json.RawMessage, s *store.Store, chat int64) (string, int, error) {
	if raw != nil {
		var role config.Role
		if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
			return "", 400, errors.New("model은 객체여야 합니다")
		}
		if err := decodeConsole(raw, &role); err != nil {
			return "", 400, err
		}
		stored, err := designStoredModel(ctx, s, chat, role)
		if errors.Is(err, sql.ErrNoRows) {
			return "", 404, err
		}
		if err != nil {
			return "", 500, err
		}
		if stored != "" {
			return stored, 200, nil
		}
		return c.designModel(ctx, role)
	}
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return "", 500, err
	}
	role := cfg.Roles.Designer
	c.modelMu.Lock()
	defer c.modelMu.Unlock()
	if err := c.designRoleWindows(ctx, role); err != nil {
		return "", 500, err
	}
	c.mu.Lock()
	selected, err := resolveRoleList("designer", role, c.catalog, slog.Default())
	c.mu.Unlock()
	if err != nil {
		return "", 400, err
	}
	role.ContextTokens = selected.ContextTokens
	snapshot := struct {
		designModelFields
		Fallback []codex.Target `json:"fallback,omitempty"`
	}{designModelFields(role), selected.Fallback}
	data, err := json.Marshal(snapshot)
	return string(data), 200, err
}

// Called with modelMu held, so discovery and the adopted snapshot share a catalog.
func (c *consoleControl) designRoleWindows(ctx context.Context, role config.Role) error {
	attempted := map[string]bool{}
	for _, entry := range role.Entries() {
		c.mu.Lock()
		_, _, err := config.ResolveContextTokens("designer", entry, c.catalog)
		c.mu.Unlock()
		if err == nil || attempted[entry.Provider] {
			continue
		}
		attempted[entry.Provider] = true
		if _, err := c.queryModels(ctx, entry.Provider); err != nil {
			return fmt.Errorf("%s 모델 목록을 조회하지 못했습니다: %w", entry.Provider, err)
		}
	}
	return nil
}

// A previously accepted selection stays usable if the current catalog is absent.
// This is only snapshot selection for a new input, never request-id comparison.
func designStoredModel(ctx context.Context, s *store.Store, chat int64, role config.Role) (string, error) {
	if chat == 0 {
		return "", nil
	}
	_, turns, err := s.DesignChat(ctx, chat)
	if err != nil {
		return "", err
	}
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Model == "" {
			continue
		}
		var saved designModelFields
		if err := json.Unmarshal([]byte(turns[i].Model), &saved); err != nil {
			return "", err
		}
		if role.Provider != saved.Provider || role.Model != saved.Model || role.Effort != saved.Effort || role.ServiceTier != saved.ServiceTier || saved.ContextTokens <= 0 {
			continue
		}
		if role.ContextTokens != 0 && role.ContextTokens != saved.ContextTokens {
			continue
		}
		role.ContextTokens = saved.ContextTokens
		data, err := json.Marshal(role)
		return string(data), err
	}
	return "", nil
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
