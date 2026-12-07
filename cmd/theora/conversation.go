package main

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (a *consoleAPI) openConversations(ctx context.Context, exe string) {
	opts := conversation.Options{Home: a.home, Profile: a.profile, Store: a.db, Worker: filepath.Join(filepath.Dir(exe), workerName), Delta: a.publishDelta,
		RunTask:  func(id string) error { return a.startDetached(exe, id) },
		StopTask: func(id string) error { return signalStop(a.home, id) },
		TaskStatus: func(ctx context.Context, id string) (string, error) {
			var args []string
			if id != "" {
				args = []string{id}
			}
			var b bytes.Buffer
			err := status(ctx, args, a.db, &b)
			return b.String(), err
		}}
	a.conversations = conversation.New(ctx, opts)
	a.loadConversationRoles()
}

func (a *consoleAPI) loadConversationRoles() {
	roles, err := provider.Load(a.home, a.profile, io.Discard, a.providerClient, a.db)
	missing := errors.Is(err, os.ErrNotExist)
	if missing {
		err = nil
	}
	// Typed nil roles must stay nil interfaces.
	var reader, judge session.Provider
	var chat func(config.Target) session.Provider
	if err == nil && !missing {
		chat = func(t config.Target) session.Provider { return roles.Chat(t) }
	}
	if roles.Reader != nil {
		reader = roles.Reader
	}
	if roles.Reviewer != nil {
		judge = roles.Reviewer
	}
	a.conversations.SetProviders(chat, reader, judge, err)
}
func (a *consoleAPI) startDetached(exe, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.starting[id] {
		return errors.New("Task가 이미 실행 중")
	}
	dir := filepath.Join(a.home, "data", "run-logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, id+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.Command(exe, "run", id)
	cmd.Stdout, cmd.Stderr = f, f
	cmd.Env = append(os.Environ(), "THEORA_HOME="+a.home)
	detach(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	a.starting[id] = true
	go func() {
		cmd.Wait()
		a.mu.Lock()
		delete(a.starting, id)
		a.mu.Unlock()
	}()
	return nil
}

func (a *consoleAPI) conversationRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/projects/branch":                       projectBranch,
		"PUT /api/conversations/mode":                    a.changeMode,
		"GET /api/conversations":                         func(r *http.Request) (any, error) { return a.conversations.List(r.URL.Query().Get("project")) },
		"GET /api/conversations/models":                  a.chatModels,
		"PUT /api/conversations/{id}/model":              a.changeModel,
		"GET /api/folders":                               a.folders,
		"POST /api/conversations":                        a.createConversation,
		"GET /api/conversations/{id}":                    a.conversationView,
		"POST /api/conversations/{id}/messages":          a.sendWord,
		"PUT /api/conversations/{id}/words/{seq}":        a.changeDelivery,
		"POST /api/conversations/{id}/interrupt":         func(r *http.Request) (any, error) { return okResult(a.conversations.Interrupt(r.PathValue("id"))) },
		"POST /api/conversations/{id}/permissions/{pid}": a.replyPermission,
		"PUT /api/conversations/{id}/mode":               a.changeMode,
		"PUT /api/conversations/{id}/todos":              a.changeTodos,
		"POST /api/conversations/{id}/seen":              func(r *http.Request) (any, error) { return okResult(a.db.SeeConversation(r.PathValue("id"))) },
		"GET /api/permissions":                           func(*http.Request) (any, error) { return a.conversations.Permissions() },
		"POST /api/permissions":                          a.addRule,
		"DELETE /api/permissions/{n}":                    a.deleteRule,
		"DELETE /api/tasks/{id}/messages/{mid}":          a.withdraw,
	} {
		mux.HandleFunc(route, jsonHandler(fn))
	}
	mux.HandleFunc("GET /api/conversations/{id}/images/{name}", a.conversationImage)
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
	c, err := a.conversations.Create(r.Context(), b.Repo, b.Task, b.Mode, model, b.Text, b.Images)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &apiError{400, err.Error()}
	}
	return c, clientError(err)
}
func (a *consoleAPI) sendWord(r *http.Request) (any, error) {
	var b struct {
		wordBody
		Later bool `json:"later"`
	}
	if err := decode(r, &b, 80<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.Send(r.PathValue("id"), b.Text, b.Images, b.Later))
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
func (a *consoleAPI) replyPermission(r *http.Request) (any, error) {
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
	if r.PathValue("id") == "" {
		return okResult(a.conversations.SetDefaultMode(b.Mode))
	}
	return okResult(a.conversations.SetMode(r.PathValue("id"), b.Mode))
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

type chatModel struct {
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Efforts  []string `json:"efforts"`
}

// chatModels lists the models of logged-in providers whose efforts are known, and the default.
func (a *consoleAPI) chatModels(r *http.Request) (any, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	accounts, err := provider.Accounts(dir)
	if err != nil {
		return nil, err
	}
	def, err := a.chatTarget(config.Target{})
	if err != nil {
		return nil, err
	}
	models := []chatModel{}
	seen := map[string]bool{}
	for _, account := range accounts {
		if seen[account.Provider] {
			continue
		}
		seen[account.Provider] = true
		known, err := a.db.LoadModels(r.Context(), account.Provider)
		if err != nil {
			return nil, err
		}
		for name, info := range known {
			if len(info.Efforts) > 0 {
				models = append(models, chatModel{account.Provider, name, info.Efforts})
			}
		}
	}
	slices.SortFunc(models, func(x, y chatModel) int {
		return cmp.Or(cmp.Compare(x.Provider, y.Provider), cmp.Compare(x.Model, y.Model))
	})
	result := map[string]any{"models": models, "default": nil}
	if def.Model != "" {
		result["default"] = def
	}
	return result, nil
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
	return a.conversations.View(r.Context(), r.PathValue("id"), before, limit)
}
func (a *consoleAPI) conversationImage(w http.ResponseWriter, r *http.Request) {
	img, err := a.conversations.Image(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		respond(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", img.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(img.Data)))
	w.Write(img.Data)
}
