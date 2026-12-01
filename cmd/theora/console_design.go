package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDesignRoutes() []consoleRoute {
	read := func(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
		consoleDesignRead(w, r, target.Store, target.Path)
	}
	return []consoleRoute{
		{path: "/design", method: http.MethodGet, shell: true},
		{match: func(path string) bool { _, ok := designAddress(path, "/design/"); return ok }, method: http.MethodGet, shell: true},
		{path: "/api/design", method: http.MethodGet, fetchSite: true, serve: read},
		{match: func(path string) bool { _, ok := designAddress(path, "/api/design/"); return ok }, method: http.MethodGet, fetchSite: true, serve: read},
		{match: func(path string) bool { _, ok := designAddress(path, "/api/design/attachment/"); return ok }, method: http.MethodGet, fetchSite: true, serve: read},
	}
}

func consoleDesignWriteRoutes() []consoleRoute {
	action := (*consoleControl).designAction
	var routes []consoleRoute
	for _, path := range []string{"/design/choice/answer", "/design/choice/close", "/design/compact", "/design/decide", "/design/delete", "/design/forward", "/design/model", "/design/read", "/design/register", "/design/reset", "/design/scope", "/design/send", "/design/stop", "/design/undo"} {
		body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
		if path == "/design/send" {
			body.limit = 16 * 1024 * 1024
		}
		routes = append(routes, consolePostRoute(path, true, true, body, action))
	}
	return routes
}

func designAddress(path, prefix string) (int64, bool) {
	if !strings.HasPrefix(path, prefix) {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(path, prefix), 10, 64)
	return id, err == nil && id > 0
}

func (c *consoleControl) designAction(ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
	s := target.Store
	if path == "/design/decide" {
		return c.assistantDecide(ctx, data, target)
	}
	if path == "/design/undo" {
		return c.assistantUndo(ctx, data, target)
	}
	if path == "/design/delete" || path == "/design/scope" || path == "/design/compact" || path == "/design/reset" {
		return c.designChange(ctx, path, data, s, target)
	}
	if path == "/design/model" {
		return c.designSaveModel(ctx, data, s)
	}
	if path == "/design/send" {
		return c.designSend(ctx, data, target)
	}
	if path == "/design/forward" {
		return c.designForward(ctx, data, target)
	}
	if path == "/design/stop" {
		return c.designStop(ctx, data, target)
	}
	if path == "/design/read" {
		return designReadMark(ctx, data, s)
	}
	if strings.HasPrefix(path, "/design/queue/") {
		return c.designQueue(ctx, path, data, s, target)
	}
	if path == "/design/choice/answer" {
		return c.designChoiceAnswer(ctx, data, s, target)
	}
	if path == "/design/choice/close" {
		return c.designChoiceClose(ctx, data, s, target)
	}
	return c.designRegister(ctx, data, s, target)
}

func designChatRow(c store.DesignChat) consoleRow {
	language := lang.Current()
	status := lang.Text(language, "대화 중")
	if c.PendingChoiceID != 0 {
		status = lang.Text(language, "답을 선택하세요")
	} else if c.Pending {
		status = lang.Text(language, "답하는 중")
	}
	if c.Error != "" {
		status = lang.Text(language, "오류")
	}
	var model json.RawMessage
	if c.Model != "" {
		model = json.RawMessage(c.Model)
	}
	return consoleRow{"kind": c.Kind, "goal": c.GoalID, "goal_seq": c.GoalSeq, "goal_title": c.GoalTitle, "mode": c.Mode, "folders": c.Folders, "checkpoint": c.Checkpoint != "", "model": model, "id": c.ID, "title": c.Title, "pending": c.Pending, "running": c.Running, "pending_choice": c.PendingChoiceID, "error": c.Error, "unread_answers": c.UnreadAnswers, "unread_errors": c.UnreadErrors, "updated_at": c.UpdatedAt, "created_at": c.CreatedAt, "status": status}
}

// Stores the read mark only; the store commit already tells the console, so this wakes no engine.
func designReadMark(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Chat  int64   `json:"chat"`
		Turns []int64 `json:"turns"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Chat <= 0 || len(input.Turns) == 0 {
		return nil, 400, errors.New(lang.Text(language, "chat과 turns를 확인하세요"))
	}
	for _, turn := range input.Turns {
		if turn <= 0 {
			return nil, 400, errors.New(lang.Text(language, "turn id는 양수여야 합니다"))
		}
	}
	read, err := s.MarkDesignTurnsRead(ctx, input.Chat, input.Turns)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 404, errors.New(lang.Text(language, "대화를 찾을 수 없습니다"))
	}
	if err != nil {
		return nil, 500, err
	}
	return consoleRow{"chat": input.Chat, "read": read}, 200, nil
}

func consoleDesignRead(w http.ResponseWriter, r *http.Request, s *store.Store, project string) {
	if r.URL.Path == "/api/design" {
		if r.URL.RawQuery != "" {
			consoleJSON(w, nil, consoleInvalid("unexpected design list query"), 400)
			return
		}
		consoleJSON(w, consoleDesignList(r.Context(), s, project), nil, 200)
		return
	}
	request, id, _, err := consoleDetailRequest(r)
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return
	}
	sources := consoleProjectSources(project)
	source, err := sources.resolve(id)
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return
	}
	if !source.Current {
		s, err = sources.open(source.ID)
		if err != nil {
			consoleJSON(w, nil, err, consoleErrorCode(err))
			return
		}
		defer func() {
			if err := s.Close(); err != nil {
				slog.Error("close design source", "project", source.ID, "error", err)
			}
		}()
	}
	if strings.HasPrefix(request.URL.Path, "/api/design/stream/") {
		feed, _ := request.Context().Value(designStreamSource{}).(designStreamSource)
		feed.project = source.Path
		request = request.WithContext(context.WithValue(request.Context(), designStreamSource{}, feed))
		consoleDesignStream(w, request, s)
		return
	}
	if request.URL.RawQuery != "" {
		consoleJSON(w, nil, consoleInvalid("unexpected design detail query"), 400)
		return
	}
	if strings.HasPrefix(request.URL.Path, "/api/design/attachment/") {
		consoleDesignAttachment(w, request, s)
		return
	}
	value, err, code := consoleDesignAPI(request, s, source.Path, project)
	if err == nil {
		chat := value.(consoleRow)["chat"].(consoleRow)
		chat["project"], chat["project_name"] = source.ID, source.Name
	}
	consoleJSON(w, value, err, code)
}

func consoleDesignList(ctx context.Context, s *store.Store, project string) consoleRow {
	sources := consoleProjectSources(project)
	rows := []consoleRow{}
	partial := sources.Error != ""
	for i := range sources.Sources {
		source := &sources.Sources[i]
		chats, err := consoleSourceChats(ctx, s, sources, *source)
		if err != nil {
			source.Error, partial = err.Error(), true
			continue
		}
		source.Error = ""
		for _, row := range chats {
			row["project"], row["project_name"] = source.ID, source.Name
			rows = append(rows, row)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i]["updated_at"].(time.Time).After(rows[j]["updated_at"].(time.Time))
	})
	return consoleRow{"chats": rows, "projects": sources.Sources, "partial": partial, "registry_error": sources.Error}
}

func designListPreview(text string) string {
	prefix := regexp.MustCompile(`^(?:>+\s*|(?:#{1,6}|[-+*]|[0-9]+[.)])\s+)+`)
	for _, line := range strings.Split(text, "\n") {
		line = prefix.ReplaceAllString(strings.Join(strings.Fields(line), " "), "")
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			continue
		}
		line = strings.NewReplacer("*", "", "_", "", "`", "").Replace(line)
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			continue
		}
		runes := []rune(line)
		if len(runes) > 80 {
			return string(runes[:80]) + "…"
		}
		return line
	}
	return ""
}

func consoleSourceChats(ctx context.Context, s *store.Store, sources consoleProjects, source consoleProjectSource) (rows []consoleRow, err error) {
	if !source.Current {
		s, err = sources.open(source.ID)
		if err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, s.Close()) }()
	}
	chats, err := s.DesignChats(ctx)
	if err != nil {
		return nil, err
	}
	for _, chat := range chats {
		row := designChatRow(chat)
		row["preview"], row["preview_mine"] = designListPreview(chat.Preview), chat.PreviewMine
		row["has_draft"], row["asks"] = chat.HasDraft, chat.Asks
		consoleGoalRoomFields(row, chat)
		rows = append(rows, row)
	}
	return rows, nil
}

func consoleDesignAPI(r *http.Request, s *store.Store, project, home string) (any, error, int) {
	value, err, code := consoleDesignDetail(r, s)
	if err == nil {
		detail := value.(consoleRow)
		runs := map[int64]assistantRunRead{}
		for _, row := range detail["turns"].([]consoleRow) {
			if err := assistantTurnFields(r.Context(), s, project, row, runs); err != nil {
				return nil, err, 500
			}
		}
		designDetailModel(detail, home)
	}
	return value, err, code
}

func consoleDesignDetail(r *http.Request, s *store.Store) (any, error, int) {
	id, ok := designAddress(r.URL.Path, "/api/design/")
	if !ok {
		return nil, errors.New("not found"), 404
	}
	return consoleDesignChat(r, s, id, s.DesignChatSnapshot)
}

func consoleDesignChat(r *http.Request, s *store.Store, id int64, readChat func(context.Context, int64) (store.DesignChat, []store.DesignDelivery, error)) (consoleRow, error, int) {
	ctx := r.Context()
	c, deliveries, err := readChat(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("not found"), 404
	}
	if err != nil {
		return nil, err, 500
	}
	turns := make([]store.DesignTurn, len(deliveries))
	for i, d := range deliveries {
		turns[i] = d.DesignTurn
	}
	stopping, err := designStopping(ctx, s, turns)
	if err != nil {
		return nil, err, 500
	}
	cleaning := false
	rows := []consoleRow{}
	uncached, cached, output := 0, 0, 0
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
	drafts, err := consoleDesignDrafts(ctx, s, id)
	if err != nil {
		return nil, err, 500
	}
	state, err := s.DesignInputState(ctx, id)
	if err != nil {
		return nil, err, 500
	}
	chat := designChatRow(c)
	consoleGoalRoomFields(chat, c)
	chat["queue_paused"], chat["registering_turn_id"], chat["last_design_turn_id"], chat["current_run"] = state.QueuePaused, state.RegisteringTurnID, state.LastDesignTurnID, state.CurrentRun
	chat["stopping"] = cleaning
	chat["uncached"], chat["cached"], chat["output"] = uncached, cached, output
	last := designContextTurn(deliveries)
	chat["context_used"], chat["context_window"] = last.ContextUsed, last.ContextWindow
	chat["context_model"], chat["context_turn"] = last.AnsweredModel, last.ID
	return consoleRow{"chat": chat, "turns": rows, "drafts": drafts}, nil, 200
}

func designContextTurn(deliveries []store.DesignDelivery) store.DesignTurn {
	var last store.DesignTurn
	for _, d := range deliveries {
		t := d.DesignTurn
		provider, model, measured := strings.Cut(t.AnsweredModel, "/")
		// Run ids follow dispatch order, unlike input ids; a run-less measurement still breaks ties by input order.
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
	row := consoleRow{"id": t.ID, "kind": t.Kind, "text": t.Text, "created_at": t.CreatedAt, "answer": t.DisplayAnswer(), "answered_at": t.AnsweredAt, "error": t.Error, "run_id": t.RunID, "stopping": stopping, "unread": t.Unread, "uncached": t.Uncached, "cached": t.Cached, "output": t.Output, "model": model, "answered_model": t.AnsweredModel, "context_used": t.ContextUsed, "context_window": t.ContextWindow, "attachments": attachments}
	if t.Kind == "task_question" {
		row["task_question_seq"], row["task_answer_input"] = t.TaskQuestionSeq, t.TaskAnswerInput
		row["task_answer_status"] = lang.Text(lang.Current(), "답 미접수")
		if t.TaskAnswerInput != 0 {
			row["task_answer_status"] = fmt.Sprintf(lang.Text(lang.Current(), "Task 답을 입력 %d로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다."), t.TaskAnswerInput)
		}
	}
	row["accepts_choices"] = t.AcceptsChoices
	row["forwardable"] = t.Answer != ""
	if len(t.Said) != 0 {
		row["said"] = t.Said
	}
	if len(t.Decision) != 0 {
		row["decision"] = t.Decision
	}
	if !t.ChoiceClosedAt.IsZero() {
		row["choice_closed_at"] = t.ChoiceClosedAt
	}
	if t.DraftAction != nil {
		row["draft_action"] = t.DraftAction
	}
	return row, nil
}

type designSendModelError struct {
	error
	status int
}

func designWriteError(ctx context.Context, s *store.Store, chat int64, err error) (consoleRow, int, error) {
	var prepared *designSendModelError
	if errors.As(err, &prepared) {
		return nil, prepared.status, prepared.error
	}
	language := lang.Current()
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
	case errors.Is(err, store.ErrGoalRoomUnfinished):
		return nil, 409, errors.New(lang.Text(language, goalRoomDeleteMessage))
	case errors.Is(err, store.ErrDesignChatRunning):
		return nil, 409, errors.New(lang.Text(language, "작업 중에는 삭제할 수 없습니다. 먼저 중지하세요."))
	case errors.Is(err, store.ErrDesignTurnPending):
		return nil, 409, errors.New(lang.Text(language, "설계자가 답하는 중입니다. 답이 끝난 뒤 다시 확인하세요"))
	case errors.Is(err, store.ErrDesignProposalAbsent):
		return nil, 409, errors.New(lang.Text(language, "최신 답에 확인할 제안이 없습니다. 새 제안을 요청하세요"))
	case errors.Is(err, store.ErrDesignNotReady), errors.Is(err, store.ErrDesignDraftChanged), errors.Is(err, store.ErrDesignAlreadyRegistered):
		return nil, 409, errors.New(lang.Text(language, "등록 준비가 된 판본이 아닙니다. 대화를 다시 확인하세요."))
	default:
		return nil, 500, err
	}
}

// Serialize chat admission with scope and label changes.
func (c *consoleControl) designSend(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	s := target.Store
	chat, input, err := designSendInput(data)
	if err != nil {
		return nil, 400, err
	}
	prior, err := s.FindDesignRequest(ctx, chat, 0, nil, input)
	if !errors.Is(err, sql.ErrNoRows) {
		return c.designDeliveryResult(ctx, s, chat, prior, err, target)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prepareDesignSend(chat, &input, target.Path)
	turn, err := s.AcceptDesignTurn(ctx, chat, input, c.now())
	return c.designDeliveryResult(ctx, s, chat, turn, err, target)
}

// The store decides whether the stored model or this prepared selection applies.
// Scope defaults are prepared here too; they only matter when this input creates a chat.
func (c *consoleControl) prepareDesignSend(chat int64, input *store.DesignTurnInput, project string) {
	model, code, err := designRequestedModel(c.home, input.RequestedModel)
	input.Model = model
	if err != nil {
		input.ModelError = &designSendModelError{error: err, status: code}
	}
	if chat != 0 {
		return
	}
	if input.GoalID == "" {
		project = c.home
	}
	defaults, err := designAssistantDefaults(project)
	if err != nil {
		input.ScopeError = err
		return
	}
	input.ScopeMode = defaults.Mode
	if input.GoalID == "" {
		input.ScopeFolders = defaults.Folders
	}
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

func (c *consoleControl) designModel(ctx context.Context, window config.RoleWindow) (string, int, error) {
	return designModel(c.home, window, false)
}

func designModel(project string, window config.RoleWindow, input bool) (string, int, error) {
	language := lang.Current()
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return "", 500, err
	}
	role := window.Target()
	roles := consoleRoleLists(cfg.Roles)
	if !containsAccount(cfg.Models.Shown, role.Provider+":"+role.Model) {
		// Inputs may carry the exact reviewer start snapshot without making it a selectable last pick.
		first, err := designRoleWindow(cfg.Roles.Reviewer.Entries()[0], cfg.Models)
		if !input || err != nil || config.NewRoleWindow(role, first.ContextTokens) != first {
			return "", 400, errors.New(lang.Text(language, "목록에 없는 모델입니다"))
		}
	}
	if cliEffortUnsupported(role.Provider, cfg.Models.Capabilities[role.Provider+":"+role.Model].ReasoningEfforts) {
		// Pickers can inherit the previous model's effort; this target has no setting to apply.
		role.Effort, window.Effort = "none", "none"
	}
	if err := checkDesignModel(role, roles, cfg.Models); err != nil {
		return "", 400, err
	}
	resolved, _, _ := config.ResolveContextTokens("designer", role, consoleSavedCatalog(cfg.Models, role.Provider))
	if window.ContextTokens != 0 && window.ContextTokens != resolved {
		return "", 400, errors.New(lang.Text(language, "context_tokens가 모델 창과 일치하지 않습니다"))
	}
	window.ContextTokens = resolved
	if window.ContextTokens <= 0 {
		return "", 400, errors.New(lang.Text(language, "이 모델의 컨텍스트 창을 모릅니다. 설정에서 컨텍스트 창을 적으세요"))
	}
	data, err := json.Marshal(window)
	if err != nil {
		return "", 500, err
	}
	return string(data), 200, nil
}

func (c *consoleControl) designRegister(ctx context.Context, data []byte, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Chat     int64  `json:"chat"`
		Draft    string `json:"draft"`
		Revision int64  `json:"revision"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if _, ok := graph.ParseDraftID(input.Draft); input.Chat <= 0 || input.Revision <= 0 || !ok {
		return nil, 400, errors.New(lang.Text(language, "chat, draft, revision을 확인하세요"))
	}
	if err := engine.CheckGateRunnable(target.Path); err != nil {
		if errors.Is(err, engine.ErrGateUnrunnable) {
			return nil, 400, err
		}
		return nil, 500, err
	}
	goalID, _, err := s.RegisterReadyDesign(ctx, input.Chat, input.Draft, input.Revision, c.now())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, 404, errors.New(lang.Text(language, "대화를 찾을 수 없습니다"))
	case errors.Is(err, store.ErrDesignNotReady), errors.Is(err, store.ErrDesignDraftChanged), errors.Is(err, store.ErrDesignAlreadyRegistered):
		return nil, 409, errors.New(lang.Text(language, "등록 준비가 된 판본이 아닙니다. 대화를 다시 확인하세요."))
	case err != nil:
		return nil, 500, err
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"goal": goalID}, 200, nil
}
