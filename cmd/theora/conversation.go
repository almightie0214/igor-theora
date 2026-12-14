package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (a *consoleAPI) openConversations(ctx context.Context, workers sandbox.WorkerGroup) error {
	if err := a.db.ResetConversationStatus(); err != nil {
		return err
	}
	opts := conversation.Options{Workers: workers, Home: a.home, Profile: a.profile, Store: a.db, Worker: filepath.Join(filepath.Dir(a.executable), workerName), Delta: a.publishDelta, SandboxChanged: a.publishSandbox, JobsChanged: a.publishJobs, TerminalsChanged: a.publishTerminals, CleanupChanged: a.settingsChanged,
		RunTask: a.startDetached,
		StopTask: func(id, reason string) error {
			return a.signalStop(id, store.StopRequest{By: "conversation", Where: "대화 도우미", Why: reason})
		},
		TaskStatus: func(ctx context.Context, id string) (string, error) {
			var args []string
			if id != "" {
				args = []string{id}
			}
			var b bytes.Buffer
			err := status(ctx, args, a.db, &b)
			return b.String(), err
		}}
	var err error
	a.conversations, err = conversation.New(ctx, opts)
	if err != nil {
		return err
	}
	a.loadConversationRoles()
	return nil
}

func (a *consoleAPI) loadConversationRoles() error {
	roles, err := provider.Load(a.home, a.profile, io.Discard, a.providerClient, a.db)
	missing := errors.Is(err, os.ErrNotExist)
	if missing {
		err = nil
	}
	// Typed nil roles must stay nil interfaces.
	var reader, design session.Provider
	var chat func(config.Target) session.Provider
	if err == nil && !missing {
		chat = func(t config.Target) session.Provider { return roles.Chat(t) }
	}
	if roles.Reader != nil {
		reader = roles.Reader
	}
	if roles.Reviewer != nil {
		design = roles.Reviewer
	}
	checker := judge.Checker{Home: a.home, Roles: roles, Problems: &a.judgeProblems}
	a.conversations.SetProviders(chat, reader, design, checker, err)
	return err
}
func (a *consoleAPI) conversationRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/projects/branch":              a.projectBranch,
		"GET /api/conversations/next-mode":      a.nextMode,
		"GET /api/conversations":                a.listConversations,
		"PUT /api/conversations/{id}/model":     a.changeModel,
		"GET /api/folders":                      a.folders,
		"POST /api/conversations":               a.createConversation,
		"GET /api/conversations/{id}":           a.open(a.conversationView),
		"GET /api/conversations/{id}/diff":      a.look(a.conversationDiff),
		"GET /api/conversations/{id}/agents":    a.look(a.conversationAgents),
		"POST /api/conversations/{id}/reveal":   a.revealFile,
		"GET /api/conversations/{id}/file-path": a.look(a.filePath),
		"GET /api/conversations/{id}/file": a.look(func(r *http.Request) (any, error) {
			f, err := a.conversations.File(r.PathValue("id"), r.URL.Query().Get("path"))
			return f, clientError(err)
		}),
		"GET /api/conversations/{id}/canvas": a.look(func(r *http.Request) (any, error) {
			frames, err := a.conversations.Canvas(r.PathValue("id"))
			return map[string]any{"frames": frames}, err
		}),
		"GET /api/conversations/{id}/visuals/{event}": a.look(func(r *http.Request) (any, error) {
			event, err := strconv.ParseInt(r.PathValue("event"), 10, 64)
			if err != nil {
				return nil, &apiError{400, "그림 번호가 숫자가 아님"}
			}
			return a.conversations.Visual(r.Context(), r.PathValue("id"), event)
		}),
		"POST /api/conversations/{id}/canvas":              a.look(a.putCanvas),
		"POST /api/conversations/{id}/canvas/save":         a.look(a.saveCanvas),
		"POST /api/conversations/{id}/turns/{seq}/restore": a.open(a.restoreTurn),
		"POST /api/conversations/{id}/messages":            a.open(a.sendWord),
		"PUT /api/conversations/{id}/words/{seq}":          a.open(a.changeDelivery),
		"POST /api/conversations/{id}/interrupt":           func(r *http.Request) (any, error) { return okResult(a.conversations.Interrupt(r.PathValue("id"))) },
		"POST /api/conversations/{id}/asks/{pid}":          a.replyAsk,
		"PUT /api/conversations/{id}/mode":                 a.changeMode,
		"PUT /api/conversations/{id}/todos":                a.changeTodos,
		"POST /api/conversations/{id}/seen":                func(r *http.Request) (any, error) { return okResult(a.db.SeeConversation(r.PathValue("id"))) },
		"GET /api/permissions":                             func(*http.Request) (any, error) { return a.conversations.Permissions() },
		"POST /api/permissions":                            a.addRule,
		"DELETE /api/permissions/{n}":                      a.deleteRule,
		"DELETE /api/tasks/{id}/messages/{mid}":            a.withdraw,
	} {
		mux.HandleFunc(route, jsonHandler(fn))
	}
	mux.HandleFunc("GET /api/conversations/{id}/images/{name}", a.conversationImage)
	mux.HandleFunc("GET /api/conversations/{id}/files/{name}", a.conversationFile)
}

func decode(r *http.Request, v any, maxBytes int64) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return &apiError{400, "요청 본문 오류: " + err.Error()}
	}
	if !errors.Is(d.Decode(new(any)), io.EOF) {
		return &apiError{400, "JSON 객체 하나가 필요함"}
	}
	return nil
}
func okResult(err error) (any, error) { return map[string]bool{"ok": true}, clientError(err) }
func clientError(err error) error {
	if err == nil || errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
		return err
	}
	return &apiError{400, err.Error()}
}

type wordBody struct {
	Text   string        `json:"text"`
	Images []codex.Image `json:"images"`
	Files  []codex.File  `json:"files"`
}

func (a *consoleAPI) createConversation(r *http.Request) (any, error) {
	var b struct {
		wordBody
		Repo, Task, Mode string
		Model            config.Target
	}
	if err := decode(r, &b, 80<<20); err != nil {
		return nil, err
	}
	model, err := a.chatTarget(b.Model)
	if err != nil {
		return nil, err
	}
	c, err := a.conversations.Create(r.Context(), b.Repo, b.Task, b.Mode, model, b.Text, b.Images, b.Files)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &apiError{400, err.Error()}
	}
	return c, clientError(err)
}

// panelComment is a comment the person left in the panel: on one line of the file or
// change view, or on a canvas frame (Canvas names it; Path and Line are then empty).
type panelComment struct {
	Canvas string `json:"canvas"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Turn   string `json:"turn"` // set for the change view: a turn number or "all"
	// Deleted marks a line the change removed; Line is then its number before the change.
	Deleted bool   `json:"deleted"`
	Quote   string `json:"quote"`
	Text    string `json:"text"`
}

// String is the comment as the assistant reads it, the one place its form is written.
func (c panelComment) String() string {
	if c.Canvas != "" {
		return "[댓글] 캔버스 " + c.Canvas + "\n" + strings.TrimSpace(c.Text)
	}
	var where []string
	switch c.Turn {
	case "":
	case "all":
		where = append(where, "변경 대화 전체")
	default:
		where = append(where, "변경 턴 "+c.Turn)
	}
	if c.Deleted {
		where = append(where, "지운 줄")
	}
	head := fmt.Sprintf("[댓글] %s:%d", c.Path, c.Line)
	if len(where) > 0 {
		head += " (" + strings.Join(where, ", ") + ")"
	}
	return head + "\n> " + strings.TrimRight(c.Quote, "\r\n") + "\n" + strings.TrimSpace(c.Text)
}

func (a *consoleAPI) sendWord(r *http.Request) (any, error) {
	var b struct {
		wordBody
		Later    bool           `json:"later"`
		Comments []panelComment `json:"comments"`
	}
	if err := decode(r, &b, 80<<20); err != nil {
		return nil, err
	}
	// The comments go ahead of the words, in the form the assistant reads.
	var blocks []string
	for _, c := range b.Comments {
		if (c.Canvas == "") == (c.Path == "" || c.Line < 1) || strings.TrimSpace(c.Text) == "" {
			return nil, &apiError{400, "댓글에는 파일과 줄 또는 캔버스 화면, 그리고 내용이 필요함"}
		}
		blocks = append(blocks, c.String())
	}
	if strings.TrimSpace(b.Text) != "" {
		blocks = append(blocks, b.Text)
	}
	return okResult(a.conversations.Send(r.PathValue("id"), strings.Join(blocks, "\n\n"), b.Images, b.Files, b.Later))
}
func (a *consoleAPI) conversationDiff(r *http.Request) (any, error) {
	q := r.URL.Query()
	turn := q.Get("turn")
	if turn == "" {
		return nil, &apiError{400, "turn이 필요함(턴 번호 또는 all)"}
	}
	changes, err := a.conversations.Changes(r.Context(), r.PathValue("id"), turn, q.Get("file"))
	return changes, clientError(err)
}

// conversationAgents is the agent graph's data: role models and Tasks from the store,
// background commands from the open session's workers.
func (a *consoleAPI) conversationAgents(r *http.Request) (any, error) {
	id := r.PathValue("id")
	agents, err := a.db.ConversationAgents(id)
	if err != nil {
		return nil, err
	}
	return struct {
		store.ConversationAgents
		Run        string             `json:"run"`
		Background []conversation.Job `json:"background"`
	}{agents, a.conversations.TerminalRun(), a.conversations.Background(id)}, nil
}
func (a *consoleAPI) restoreTurn(r *http.Request) (any, error) {
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil || seq < 1 {
		return nil, &apiError{400, "잘못된 턴 순번"}
	}
	return okResult(a.conversations.RestoreTurn(r.Context(), r.PathValue("id"), seq))
}
func (a *consoleAPI) changeDelivery(r *http.Request) (any, error) {
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil {
		return nil, &apiError{400, "잘못된 말 순번"}
	}
	var b struct{ Delivery string }
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	return okResult(a.conversations.SetDelivery(r.PathValue("id"), seq, b.Delivery))
}
func (a *consoleAPI) replyAsk(r *http.Request) (any, error) {
	var ans conversation.Answer
	if err := decode(r, &ans, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.Reply(r.PathValue("id"), r.PathValue("pid"), ans))
}
func (a *consoleAPI) changeMode(r *http.Request) (any, error) {
	var b struct{ Mode string }
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	if err := a.conversations.SetMode(r.PathValue("id"), b.Mode); err != nil {
		return okResult(err)
	}
	a.settingsChanged()
	return okResult(nil)
}
func (a *consoleAPI) nextMode(*http.Request) (any, error) {
	mode, err := a.db.NextConversationMode()
	return map[string]string{"mode": mode}, err
}
func (a *consoleAPI) folders(r *http.Request) (any, error) {
	list, err := a.conversations.Folders(r.URL.Query().Get("path"))
	return list, clientError(err)
}
func (a *consoleAPI) changeModel(r *http.Request) (any, error) {
	var b config.Target
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	model, err := a.chatTarget(b)
	if err != nil {
		return nil, err
	}
	return okResult(a.conversations.SetModel(r.PathValue("id"), model))
}

// chatTarget fills an unchosen model from roles.assistant. The assistant's own model keeps its service tier.
func (a *consoleAPI) chatTarget(t config.Target) (config.Target, error) {
	roles, err := configuredRoles(a.home)
	if err != nil || len(roles.Assistant) == 0 {
		return t, err
	}
	d := roles.Assistant[0]
	if t.Provider == "" && t.Model == "" {
		t = d
	} else if t.Provider == d.Provider && t.Model == d.Model {
		t.ServiceTier = d.ServiceTier
	}
	t.ContextWindow = 0
	return t, nil
}

func (a *consoleAPI) changeTodos(r *http.Request) (any, error) {
	var b struct{ Items []store.Todo }
	if err := decode(r, &b, 4<<20); err != nil {
		return nil, err
	}
	if b.Items == nil {
		return nil, &apiError{400, "items 배열이 필요함"}
	}
	return okResult(a.db.SetTodos(r.PathValue("id"), b.Items, true))
}
func (a *consoleAPI) addRule(r *http.Request) (any, error) {
	var b permission.Rule
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.AddRule(b))
}
func (a *consoleAPI) deleteRule(r *http.Request) (any, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return nil, &apiError{400, "잘못된 규칙 번호"}
	}
	var expected permission.Rule
	if err := decode(r, &expected, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.DeleteRule(n, expected))
}
func (a *consoleAPI) withdraw(r *http.Request) (any, error) {
	n, err := cursor(r.PathValue("mid"))
	if err != nil {
		return nil, err
	}
	return okResult(a.db.Withdraw(r.PathValue("id"), n))
}
func (a *consoleAPI) conversationView(r *http.Request) (any, error) {
	q := r.URL.Query()
	var before int64
	limit := 50
	var err error
	if q.Has("before") {
		before, err = cursor(q.Get("before"))
		if err != nil {
			return nil, err
		}
	}
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			return nil, &apiError{400, "limit은 1~200 사이여야 함"}
		}
	}
	view, err := a.conversations.View(r.Context(), r.PathValue("id"), before, limit)
	return struct {
		conversation.View
		CanReveal bool `json:"can_reveal"`
	}{view, r.Host == a.addr}, err
}
func (a *consoleAPI) conversationImage(w http.ResponseWriter, r *http.Request) {
	img, err := a.conversations.Image(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		respond(w, nil, err)
		return
	}
	attached(w, img.Mime, img.Data)
}

// conversationFile serves a file a person attached: a PDF as it came, text as UTF-8.
func (a *consoleAPI) conversationFile(w http.ResponseWriter, r *http.Request) {
	mime, data, err := a.conversations.AttachedFile(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		respond(w, nil, err)
		return
	}
	attached(w, mime, data)
}

// attached writes an attachment under the type it was stored as, never one the browser guesses.
func attached(w http.ResponseWriter, mime string, data []byte) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// putCanvas places a drawing from the chat, named by its event id, on the canvas; the same title replaces that frame.
func (a *consoleAPI) putCanvas(r *http.Request) (any, error) {
	var b struct{ Visual int64 }
	if err := decode(r, &b, 1<<10); err != nil {
		return nil, err
	}
	return okResult(a.conversations.PutVisual(r.Context(), r.PathValue("id"), b.Visual))
}

// saveCanvas copies frames into a folder of the project the person chose. Files already
// there are reported and kept unless the person chose to overwrite them.
func (a *consoleAPI) saveCanvas(r *http.Request) (any, error) {
	var b struct {
		Folder    string
		Names     []string
		Overwrite bool
	}
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	out, err := a.conversations.SaveCanvas(r.PathValue("id"), b.Folder, b.Names, b.Overwrite)
	return out, clientError(err)
}
