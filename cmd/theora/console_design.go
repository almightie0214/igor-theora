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
	if path == "/assistant/decide" {
		return c.assistantDecide(ctx, data, s)
	}
	if path == "/assistant/undo" {
		return c.assistantUndo(ctx, data, s)
	}
	if path == "/design/send" {
		return c.designSend(ctx, data, s)
	}
	if path == "/design/stop" {
		return c.designStop(ctx, data, s)
	}
	if strings.HasPrefix(path, "/design/queue/") {
		return c.designQueue(ctx, path, data, s)
	}
	if path == "/design/choice/answer" {
		return c.designChoiceAnswer(ctx, data, s)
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
	return consoleRow{"id": c.ID, "title": c.Title, "draft_id": c.DraftID, "draft_title": c.DraftTitle, "revision": c.Revision, "pending": c.Pending, "pending_choice": c.PendingChoiceID, "error": c.Error, "goal_id": c.GoalID, "goal_seq": c.GoalSeq, "updated_at": c.UpdatedAt, "created_at": c.CreatedAt, "status": status}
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
	return consoleDesignDetail(r, s)
}

func consoleDesignDetail(r *http.Request, s *store.Store) (any, error, int) {
	id, ok := designAddress(r.URL.Path, "/api/design/")
	if !ok {
		return nil, errors.New("not found"), 404
	}
	return consoleDesignChat(r, s, id)
}

func consoleDesignChat(r *http.Request, s *store.Store, id int64) (consoleRow, error, int) {
	ctx := r.Context()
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
	deliveries, err := s.DesignDeliveries(ctx, id)
	if err != nil {
		return nil, err, 500
	}
	for _, d := range deliveries {
		t := d.DesignTurn
		row, err := designTurnRow(t, stopping[t.RunID])
		if err != nil {
			return nil, err, 500
		}
		designDeliveryFields(row, d)
		rows = append(rows, row)
		cleaning = cleaning || stopping[t.RunID]
		uncached += t.Uncached
		cached += t.Cached
		output += t.Output
	}
	var draft any
	if len(c.Draft) != 0 {
		if err := json.Unmarshal(c.Draft, &draft); err != nil {
			return nil, err, 500
		}
	}
	state, err := s.DesignInputState(ctx, id)
	if err != nil {
		return nil, err, 500
	}
	chat := designChatRow(c)
	chat["queue_paused"], chat["registering_turn_id"], chat["last_design_turn_id"], chat["current_run"] = state.QueuePaused, state.RegisteringTurnID, state.LastDesignTurnID, state.CurrentRun
	chat["stopping"] = cleaning
	chat["uncached"], chat["cached"], chat["output"] = uncached, cached, output
	last := designContextTurn(deliveries)
	chat["context_used"], chat["context_window"] = last.ContextUsed, last.ContextWindow
	chat["context_model"], chat["context_turn"] = last.AnsweredModel, last.ID
	return consoleRow{"chat": chat, "turns": rows, "draft": draft}, nil, 200
}

func designContextTurn(deliveries []store.DesignDelivery) store.DesignTurn {
	var last store.DesignTurn
	for _, d := range deliveries {
		t := d.DesignTurn
		provider, model, measured := strings.Cut(t.AnsweredModel, "/")
		// Runs are allocated in dispatch order; input ids are not. Run-less
		// historical measurements retain their existing input-order tie break.
		if measured && provider != "" && model != "" && t.RunID >= last.RunID {
			last = t
		}
	}
	return last
}

func designTurnRow(t store.DesignTurn, stopping bool) (consoleRow, error) {
	var model any
	if t.Model != "" {
		if err := json.Unmarshal([]byte(t.Model), &model); err != nil {
			return nil, err
		}
	}
	attachments := []consoleRow{}
	for _, a := range t.Attachments {
		attachments = append(attachments, consoleRow{"id": a.ID, "name": a.Name, "mime": a.Mime, "size": a.Size})
	}
	row := consoleRow{"id": t.ID, "kind": t.Kind, "text": t.Text, "created_at": t.CreatedAt, "answer": t.Answer, "answered_at": t.AnsweredAt, "error": t.Error, "run_id": t.RunID, "stopping": stopping, "uncached": t.Uncached, "cached": t.Cached, "output": t.Output, "model": model, "answered_model": t.AnsweredModel, "context_used": t.ContextUsed, "context_window": t.ContextWindow, "attachments": attachments}
	row["accepts_choices"] = t.AcceptsChoices
	if len(t.Decision) != 0 {
		row["decision"] = t.Decision
	}
	if t.DraftAction != nil {
		row["draft_action"] = t.DraftAction
	}
	return row, nil
}

func designWriteError(ctx context.Context, s *store.Store, chat int64, err error) (consoleRow, int, error) {
	var attachment *store.DesignAttachmentError
	if errors.As(err, &attachment) {
		return nil, 400, err
	}
	switch {
	case err == nil:
		return nil, 200, nil
	case errors.Is(err, sql.ErrNoRows):
		return nil, 404, errors.New("not found")
	case errors.Is(err, store.ErrDesignRequestChanged), errors.Is(err, store.ErrDesignQueueChanged), errors.Is(err, store.ErrDesignChoicePending), errors.Is(err, store.ErrDesignChoiceStale), errors.Is(err, store.ErrDesignTurnChatMismatch):
		return nil, 409, err
	case errors.Is(err, store.ErrDesignChatRegistered):
		return nil, 409, errors.New("이미 등록된 대화입니다")
	case errors.Is(err, store.ErrDesignRegistering):
		return nil, 409, errors.New("Goal을 등록하는 중입니다")
	case errors.Is(err, store.ErrDesignTurnPending):
		return nil, 409, errors.New("설계자가 답하는 중입니다. 답이 끝난 뒤 다시 확인하세요")
	case errors.Is(err, store.ErrDesignProposalAbsent):
		return nil, 409, errors.New("최신 답에 확인할 제안이 없습니다. 새 제안을 요청하세요")
	case errors.Is(err, store.ErrDesignConfirmation):
		return nil, 409, errors.New("제안의 확인 문구와 일치하지 않습니다. id와 revision을 확인하세요")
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

func designMessageConfirmation(ctx context.Context, s *store.Store, input designInput) (bool, error) {
	if input.Mode != "" && input.Mode != "send" || !designConfirmationInput(input.Text) {
		return false, nil
	}
	if input.Chat == 0 {
		return true, nil
	}
	chat, _, err := s.DesignChat(ctx, input.Chat)
	return chat.Kind != "assistant", err
}

// Admission and cleanup of old UI registration markers share the instance lock.
func (c *consoleControl) designSend(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var input designInput
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	turnInput, err := input.turnInput(false)
	if err != nil {
		return nil, 400, err
	}
	prior, err := s.FindDesignRequest(ctx, input.Chat, 0, "", turnInput)
	if !errors.Is(err, sql.ErrNoRows) {
		return c.designDeliveryResult(ctx, s, input.Chat, prior, err)
	}
	confirmation, err := designMessageConfirmation(ctx, s, input)
	if err != nil {
		return designWriteError(ctx, s, input.Chat, err)
	}
	if confirmation {
		if input.RequestID == "" || input.Chat == 0 {
			return c.designDecision(ctx, s, input.Chat, turnInput)
		}
		if _, err := c.beginDesignDecision(ctx, s, input.Chat, turnInput); err != nil {
			return designWriteError(ctx, s, input.Chat, err)
		}
		prior, err = s.FindDesignRequest(ctx, input.Chat, 0, "", turnInput)
		return c.designDeliveryResult(ctx, s, input.Chat, prior, err)
	}
	model, code, err := c.designInputModel(ctx, input.Model, s, input.Chat)
	if err != nil {
		return nil, code, err
	}
	turnInput.Model = model
	c.mu.Lock()
	turn, err := s.AcceptDesignTurn(ctx, input.Chat, turnInput, c.now())
	if errors.Is(err, store.ErrDesignRegistering) {
		err = s.CancelDesignRegistration(ctx, input.Chat)
		if err == nil {
			turn, err = s.AcceptDesignTurn(ctx, input.Chat, turnInput, c.now())
		}
	}
	c.mu.Unlock()
	return c.designDeliveryResult(ctx, s, input.Chat, turn, err)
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
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return "", 500, err
	}
	c.modelMu.Lock()
	defer c.modelMu.Unlock()
	// The menu queries live models too; validate against the current provider list.
	_, lookupErr := c.queryModels(ctx, role.Provider)
	c.mu.Lock()
	defer c.mu.Unlock()
	roles := consoleRoleLists(cfg.Roles)
	items, supported := consoleModelChoices(roles, c.listed, c.catalog)[role.Provider]
	if !supported {
		return "", 400, errors.New("모델 provider를 확인하세요")
	}
	found := false
	for _, item := range items {
		if item.ID == role.Model {
			found = true
		}
	}
	if !found {
		if lookupErr != nil {
			return "", 500, fmt.Errorf("모델 목록을 조회하지 못했습니다: %w", lookupErr)
		}
		return "", 400, errors.New("목록에 없는 모델입니다")
	}
	if err := c.checkDesignModel(role, roles); err != nil {
		return "", 400, err
	}
	requestedWindow := role.ContextTokens
	role.ContextTokens = 0
	window := designWindow(role, roles, c.catalog)
	if requestedWindow != 0 && requestedWindow != window {
		return "", 400, errors.New("context_tokens가 모델 창과 일치하지 않습니다")
	}
	role.ContextTokens = window
	if role.ContextTokens <= 0 {
		return "", 400, errors.New("이 모델의 컨텍스트 창을 모릅니다. 설정에서 컨텍스트 창을 적으세요")
	}
	data, err := json.Marshal(role)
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
	return nil, 409, errors.New("등록은 대화에서 요청하면 설계 리뷰 PASS 뒤 진행됩니다")
}
