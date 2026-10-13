package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func designAddress(path, prefix string) (int64, bool) {
	if !strings.HasPrefix(path, prefix) {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(path, prefix), 10, 64)
	return id, err == nil && id > 0
}

func (c *consoleControl) designAction(ctx context.Context, path string, data []byte, s *store.Store) (consoleRow, int, error) {
	if path == "/design/send" {
		return c.designSend(ctx, data, s)
	}
	if path == "/design/stop" {
		return c.designStop(ctx, data, s)
	}
	return c.designRegister(ctx, data, s)
}

func designChatRow(c store.DesignChat) consoleRow {
	status := "대화 중"
	if c.Pending {
		status = "답하는 중"
	}
	if c.Error != "" {
		status = "오류"
	}
	if c.GoalID != "" {
		status = "등록됨"
	}
	return consoleRow{"id": c.ID, "title": c.Title, "draft_id": c.DraftID, "draft_title": c.DraftTitle, "revision": c.Revision, "pending": c.Pending, "error": c.Error, "goal_id": c.GoalID, "goal_seq": c.GoalSeq, "updated_at": c.UpdatedAt, "created_at": c.CreatedAt, "status": status}
}

func consoleDesignAPI(r *http.Request, s *store.Store) (any, error, int) {
	ctx := r.Context()
	if r.URL.Path == "/api/design" {
		chats, err := s.DesignChats(ctx)
		rows := []consoleRow{}
		for _, c := range chats {
			rows = append(rows, designChatRow(c))
		}
		return consoleRow{"chats": rows}, err, consoleErrorCode(err)
	}
	id, ok := designAddress(r.URL.Path, "/api/design/")
	if !ok {
		return nil, errors.New("not found"), 404
	}
	c, turns, err := s.DesignChat(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("not found"), 404
	}
	if err != nil {
		return nil, err, 500
	}
	stopping, err := designStopping(ctx, s, turns)
	if err != nil {
		return nil, err, 500
	}
	cleaning := false
	rows := []consoleRow{}
	uncached, cached, output := 0, 0, 0
	var used, window int64
	for _, t := range turns {
		var model any
		if t.Model != "" {
			if err := json.Unmarshal([]byte(t.Model), &model); err != nil {
				return nil, err, 500
			}
		}
		attachments := []consoleRow{}
		for _, a := range t.Attachments {
			attachments = append(attachments, consoleRow{"id": a.ID, "name": a.Name, "mime": a.Mime, "size": a.Size})
		}
		rows = append(rows, consoleRow{"id": t.ID, "text": t.Text, "created_at": t.CreatedAt, "answer": t.Answer, "answered_at": t.AnsweredAt, "error": t.Error, "run_id": t.RunID, "stopping": stopping[t.RunID], "uncached": t.Uncached, "cached": t.Cached, "output": t.Output, "model": model, "answered_model": t.AnsweredModel, "context_used": t.ContextUsed, "context_window": t.ContextWindow, "attachments": attachments})
		cleaning = cleaning || stopping[t.RunID]
		uncached += t.Uncached
		cached += t.Cached
		output += t.Output
		if t.Answer != "" {
			used, window = t.ContextUsed, t.ContextWindow
		}
	}
	var draft any
	if len(c.Draft) != 0 {
		if err := json.Unmarshal(c.Draft, &draft); err != nil {
			return nil, err, 500
		}
	}
	chat := designChatRow(c)
	chat["stopping"] = cleaning
	chat["uncached"], chat["cached"], chat["output"] = uncached, cached, output
	chat["context_used"], chat["context_window"] = used, window
	return consoleRow{"chat": chat, "turns": rows, "draft": draft}, nil, 200
}

func designWriteError(ctx context.Context, s *store.Store, chat int64, err error) (consoleRow, int, error) {
	var attachment *store.DesignAttachmentError
	if errors.As(err, &attachment) {
		return nil, 400, err
	}
	switch {
	case err == nil:
		return nil, 200, nil
	case errors.Is(err, store.ErrDesignChatRegistered):
		return nil, 409, errors.New("이미 등록된 대화입니다")
	case errors.Is(err, store.ErrDesignRegistering):
		return nil, 409, errors.New("Goal을 등록하는 중입니다")
	case errors.Is(err, store.ErrDesignTurnPending):
		return nil, 409, errors.New("설계자가 답하는 중입니다. 답이 끝난 뒤 다시 확인하세요")
	case errors.Is(err, store.ErrDesignDraftChanged):
		c, _, readErr := s.DesignChat(ctx, chat)
		if readErr != nil {
			return nil, 500, readErr
		}
		return nil, 409, fmt.Errorf("초안이 바뀌었습니다 (r%d). 다시 확인하세요", c.Revision)
	default:
		return nil, 500, err
	}
}

// Admission and stale-marker cleanup share the instance lock with registration.
func (c *consoleControl) designSend(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var input struct {
		Chat  int64  `json:"chat"`
		Text  string `json:"text"`
		Model *struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
			Effort   string `json:"effort"`
		} `json:"model"`
		Attachments []struct {
			Name string `json:"name"`
			Mime string `json:"mime"`
			Data []byte `json:"data"`
		} `json:"attachments"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Chat < 0 || strings.TrimSpace(input.Text) == "" || len(input.Text) > 32768 {
		return nil, 400, errors.New("메시지는 비어 있지 않은 32 KiB 이하의 text여야 합니다")
	}
	turnInput := store.DesignTurnInput{Text: input.Text}
	if input.Model != nil {
		model, code, err := c.designModel(ctx, config.Role{Provider: input.Model.Provider, Model: input.Model.Model, Effort: input.Model.Effort})
		if err != nil {
			return nil, code, err
		}
		turnInput.Model = model
	}
	for _, a := range input.Attachments {
		turnInput.Attachments = append(turnInput.Attachments, store.DesignAttachment{Name: a.Name, Mime: a.Mime, Data: a.Data})
	}
	c.mu.Lock()
	chat, turn, err := s.AddDesignTurn(ctx, input.Chat, turnInput, c.now())
	if errors.Is(err, store.ErrDesignRegistering) && !c.designRegistering[input.Chat] {
		err = s.CancelDesignRegistration(ctx, input.Chat)
		if err == nil {
			chat, turn, err = s.AddDesignTurn(ctx, input.Chat, turnInput, c.now())
		}
	}
	c.mu.Unlock()
	if err != nil {
		return designWriteError(ctx, s, input.Chat, err)
	}
	c.wakeSettings(c.wake)
	return consoleRow{"chat": chat, "turn": turn}, 200, nil
}

func consoleDesignAttachment(w http.ResponseWriter, r *http.Request, s *store.Store) {
	id, ok := designAddress(r.URL.Path, "/api/design/attachment/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	a, err := s.DesignAttachmentData(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		consoleJSON(w, nil, err, 500)
		return
	}
	mime := a.Mime
	if mime == "text/plain" {
		mime += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(a.Data)
}

func (c *consoleControl) designModel(ctx context.Context, role config.Role) (string, int, error) {
	levels := map[string][]string{"codex": {"low", "medium", "high", "xhigh"}, "claude": {"low", "medium", "high"}, "xai": {"low", "high"}}
	if !containsAccount(levels[role.Provider], role.Effort) {
		return "", 400, errors.New("모델 provider와 effort를 확인하세요")
	}
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return "", 500, err
	}
	c.modelMu.Lock()
	defer c.modelMu.Unlock()
	// The menu queries live models too; validate against the current provider list.
	if _, err := c.queryModels(ctx, role.Provider); err != nil {
		return "", 500, fmt.Errorf("모델 목록을 조회하지 못했습니다: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	roles := consoleRoleLists(cfg.Roles)
	found := false
	for _, item := range consoleModelChoices(roles, c.listed, c.catalog)[role.Provider] {
		if item.ID == role.Model {
			found = true
		}
	}
	if !found {
		return "", 400, errors.New("목록에 없는 모델입니다")
	}
	role.ContextTokens = designWindow(role, roles, c.catalog)
	if role.ContextTokens <= 0 {
		return "", 400, errors.New("이 모델의 컨텍스트 창을 모릅니다. 설정에서 컨텍스트 창을 적으세요")
	}
	data, err := json.Marshal(consoleRow{"provider": role.Provider, "model": role.Model, "effort": role.Effort, "context_tokens": role.ContextTokens})
	if err != nil {
		return "", 500, err
	}
	return string(data), 200, nil
}

func designWindow(target config.Role, roles map[string][]config.Role, catalog map[string]int) int {
	matches := func(r config.Role) bool {
		return r.Provider == target.Provider && r.Model == target.Model && r.ContextTokens > 0
	}
	for _, r := range roles["designer"] {
		if matches(r) {
			return r.ContextTokens
		}
	}
	if window, _, err := config.ResolveContextTokens("designer", target, catalog); err == nil && window > 0 {
		return window
	}
	window := 0
	for name, entries := range roles {
		if name == "designer" {
			continue
		}
		for _, r := range entries {
			if matches(r) && (window == 0 || r.ContextTokens < window) {
				window = r.ContextTokens
			}
		}
	}
	return window
}

func (c *consoleControl) beginDesign(ctx context.Context, s *store.Store, chat, revision int64) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.designRegistering[chat] {
		return nil, store.ErrDesignRegistering
	}
	if c.designRegistering == nil {
		c.designRegistering = make(map[int64]bool)
	}
	c.designRegistering[chat] = true
	card, err := s.BeginDesignRegistration(ctx, chat, revision)
	if errors.Is(err, store.ErrDesignRegistering) {
		err = s.CancelDesignRegistration(ctx, chat)
		if err == nil {
			card, err = s.BeginDesignRegistration(ctx, chat, revision)
		}
	}
	if err != nil {
		delete(c.designRegistering, chat)
	}
	return card, err
}

func (c *consoleControl) designRegister(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var input struct {
		Chat     int64 `json:"chat"`
		Revision int64 `json:"revision"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Chat <= 0 || input.Revision < 0 {
		return nil, 400, errors.New("chat과 revision을 확인하세요")
	}
	card, err := c.beginDesign(ctx, s, input.Chat, input.Revision)
	if err != nil {
		return designWriteError(ctx, s, input.Chat, err)
	}
	defer func() { c.mu.Lock(); delete(c.designRegistering, input.Chat); c.mu.Unlock() }()
	result, code, err := c.goal(ctx, card, s)
	// Complete the durable marker even if the HTTP client has disconnected.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil {
		if cancelErr := s.CancelDesignRegistration(finish, input.Chat); cancelErr != nil {
			return nil, 500, errors.Join(err, cancelErr)
		}
		var exists *goalExistsError
		if errors.As(err, &exists) {
			err = fmt.Errorf("이미 같은 id의 Goal %s가 있습니다. Goal 화면에서 확인하세요.", exists.id)
		}
		return nil, code, err
	}
	var goal struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(card, &goal); err != nil {
		return nil, 500, err
	}
	if err := s.FinishDesignRegistration(finish, input.Chat, goal.ID, c.now()); err != nil {
		return nil, 500, err
	}
	result["goal"] = goal.ID
	return result, 200, nil
}
