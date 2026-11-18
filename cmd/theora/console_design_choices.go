package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func (c *consoleControl) designInputModel(ctx context.Context, raw json.RawMessage, s *store.Store, chat int64) (string, int, error) {
	if raw == nil && chat > 0 {
		room, _, err := s.DesignChat(ctx, chat)
		if err != nil {
			return "", consoleErrorCode(err), err
		}
		if room.Model != "" {
			return room.Model, 200, nil
		}
	}
	return designRequestedModel(c.home, raw)
}

func designRequestedModel(project string, raw json.RawMessage) (string, int, error) {
	if raw == nil {
		return designInitialModel(project)
	}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return "", 400, errors.New(lang.Text(lang.Current(), "model은 객체여야 합니다"))
	}
	var window config.RoleWindow
	if err := decodeConsole(raw, &window); err != nil {
		return "", 400, err
	}
	return designModel(project, window, true)
}

func designInitialModel(project string) (string, int, error) {
	if raw, err := fileio.ReadFile(settingsFileIn("design-model.json")); err == nil {
		var window config.RoleWindow
		if decodeConsole(raw, &window) == nil {
			if model, code, err := designModel(project, window, false); err == nil {
				return model, code, nil
			}
		}
	}
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return "", 500, err
	}
	role := cfg.Roles.Reviewer.Entries()[0]
	role.Fallback = nil
	window, err := designRoleWindow(role, cfg.Models)
	if err != nil {
		return "", 400, err
	}
	data, err := json.Marshal(window)
	return string(data), 200, err
}

func designRoleWindow(role config.Role, models config.Models) (config.RoleWindow, error) {
	window, _, err := config.ResolveContextTokens("reviewer", role, consoleSavedCatalog(models, role.Provider))
	if err != nil {
		return config.RoleWindow{}, err
	}
	return config.NewRoleWindow(role, window), nil
}

func (c *consoleControl) designChoiceClose(ctx context.Context, data []byte, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Chat   int64 `json:"chat"`
		Source int64 `json:"source_turn_id"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Chat <= 0 || input.Source <= 0 {
		return nil, 400, errors.New(lang.Text(lang.Current(), "chat과 source_turn_id는 양수여야 합니다"))
	}
	if err := s.CloseDesignChoice(ctx, input.Chat, input.Source, c.now()); err != nil {
		return designWriteError(ctx, s, input.Chat, err)
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": input.Chat}, 200, nil
}

func (c *consoleControl) designChoiceAnswer(ctx context.Context, data []byte, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var in struct {
		Chat           int64                `json:"chat"`
		Source         int64                `json:"source_turn_id"`
		Model          json.RawMessage      `json:"model"`
		Mode           string               `json:"mode"`
		RequestID      string               `json:"request_id"`
		AcceptsChoices bool                 `json:"accepts_choices"`
		Answers        []store.DesignAnswer `json:"answers"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	input, err := (designInput{Chat: in.Chat, Model: in.Model, Mode: in.Mode, RequestID: in.RequestID, AcceptsChoices: in.AcceptsChoices}).turnInput(true)
	if err != nil {
		return nil, 400, err
	}
	if in.Chat <= 0 || in.Source <= 0 || (in.Mode != "" && in.Mode != "send") {
		return nil, 400, errors.New(lang.Text(language, "질문 답은 chat, source_turn_id와 질문 수만큼의 answers(option_id)가 필요합니다"))
	}
	answers := in.Answers
	// Cloning copies the source scope; serialize it with scope edits and labels.
	c.mu.Lock()
	defer c.mu.Unlock()
	prior, err := s.FindDesignRequest(ctx, in.Chat, in.Source, answers, input)
	if !errors.Is(err, sql.ErrNoRows) {
		return c.designDeliveryResult(ctx, s, in.Chat, prior, err, target)
	}
	card, code, err := designChoiceAnswers(ctx, s, in.Chat, in.Source, answers)
	if err != nil {
		return nil, code, err
	}
	if card.Kind == "register" && len(answers) == 1 && answers[0].OptionID == "go" {
		if err := engine.CheckGateRunnable(target.Path); err != nil {
			if errors.Is(err, engine.ErrGateUnrunnable) {
				return nil, 400, err
			}
			return nil, 500, err
		}
	}
	input.Model, code, err = c.designInputModel(ctx, in.Model, s, in.Chat)
	if err != nil {
		return nil, code, err
	}
	d, err := s.AnswerDesignChoice(ctx, in.Chat, in.Source, answers, input, c.now())
	return c.designDeliveryResult(ctx, s, in.Chat, d, err, target)
}

// Pre-admission read of the stored card; the store repeats the same rules under writer authority.
type designAnswerCard struct {
	Kind      string `json:"kind"`
	Questions []struct {
		Options []struct {
			ID string `json:"id"`
		} `json:"options"`
	} `json:"questions"`
}

func designChoiceAnswers(ctx context.Context, s *store.Store, chat, source int64, answers []store.DesignAnswer) (designAnswerCard, int, error) {
	var card designAnswerCard
	state, turns, err := s.DesignChat(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return card, 404, err
	}
	if err != nil {
		return card, 500, err
	}
	if state.PendingChoiceID != source {
		return card, 409, store.ErrDesignChoiceStale
	}
	for _, turn := range turns {
		if turn.ID != source || len(turn.Decision) == 0 {
			continue
		}
		if err := json.Unmarshal(turn.Decision, &card); err != nil {
			return card, 500, err
		}
		code, err := designAnswersValid(card, answers)
		return card, code, err
	}
	return card, 409, store.ErrDesignChoiceStale
}

func designAnswersValid(card designAnswerCard, answers []store.DesignAnswer) (int, error) {
	language := lang.Current()
	if len(answers) != len(card.Questions) {
		return 400, errors.New(lang.Text(language, "답의 수가 질문 수와 다릅니다"))
	}
	total := 0
	for i, item := range answers {
		if item.OptionID == "" || !designOptionIn(card.Questions[i].Options, item.OptionID) {
			return 400, errors.New(lang.Text(language, "option_id가 질문에 없습니다"))
		}
		if item.Text != "" && strings.TrimSpace(item.Text) == "" {
			return 400, errors.New(lang.Text(language, "답 text는 공백만일 수 없습니다"))
		}
		total += len(item.Text)
	}
	if total > 32*1024 {
		return 400, errors.New(lang.Text(language, "답 text는 합계 32 KiB 이하여야 합니다"))
	}
	return 200, nil
}

func designOptionIn(options []struct {
	ID string `json:"id"`
}, id string) bool {
	for _, option := range options {
		if option.ID == id {
			return true
		}
	}
	return false
}
