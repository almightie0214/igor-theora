package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func respond(w http.ResponseWriter, data any, err error) {
	status := http.StatusOK
	if err != nil {
		status = http.StatusInternalServerError
		if api, ok := errors.AsType[*apiError](err); ok {
			status = api.status
		} else if errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		data = map[string]string{"error": err.Error()}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

type endpoint func(*http.Request) (any, error)

func jsonHandler(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { data, err := fn(r); respond(w, data, err) }
}

var tailHost = regexp.MustCompile(`(?i)^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+ts\.net$`)

func (a *consoleAPI) allowed(r *http.Request) bool {
	tail := tailHost.MatchString(r.Host)
	if _, funnel := r.Header["Tailscale-Funnel-Request"]; funnel || (!tail && r.Host != a.addr) {
		return false
	}
	origin := r.Header.Values("Origin")
	return r.Method == "GET" || r.Method == "HEAD" || len(origin) == 0 || (len(origin) == 1 && (origin[0] == "http://"+a.addr || tail && origin[0] == "https://"+r.Host))
}

func (a *consoleAPI) routes() http.Handler {
	mux := http.NewServeMux()
	a.conversationRoutes(mux)
	routes := map[string]endpoint{
		"GET /api/health":                                a.health,
		"GET /api/push/key":                              a.pushKey,
		"POST /api/push/subscribe":                       a.subscribePush,
		"POST /api/push/unsubscribe":                     a.unsubscribePush,
		"GET /api/projects":                              func(*http.Request) (any, error) { return a.db.Projects() },
		"GET /api/tasks":                                 a.tasks,
		"GET /api/tasks/{id}":                            a.detail,
		"GET /api/tasks/{id}/sessions/{sid}/transcript":  a.transcript,
		"GET /api/tasks/{id}/sessions/{sid}/entries/{n}": a.entry,
		"GET /api/tasks/{id}/sessions/{sid}/head":        a.head,
		"GET /api/tasks/{id}/diff":                       a.diff,
		"GET /api/inbox":                                 a.inbox,
		"POST /api/inbox/read":                           a.read,
		"POST /api/tasks/{id}/stop": func(r *http.Request) (any, error) {
			return map[string]bool{"ok": true}, signalStop(a.home, r.PathValue("id"))
		},
		"GET /api/accounts": func(*http.Request) (any, error) { return a.db.Accounts() },
	}
	for path, fn := range routes {
		mux.HandleFunc(path, jsonHandler(fn))
	}
	mux.HandleFunc("GET /api/events", a.events)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.allowed(r) {
			respond(w, nil, &apiError{403, "허용되지 않은 요청 출처"})
			return
		}
		if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
			serveConsoleFile(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (a *consoleAPI) health(*http.Request) (any, error) {
	_, err := a.subscription()
	if first := a.db.NotificationError(); first != nil {
		err = first
	}
	data := map[string]any{"ok": err == nil}
	a.mu.Lock()
	data["last_push_failure"] = a.lastPushFailure
	a.mu.Unlock()
	if err != nil {
		data["notification_error"] = err.Error()
	}
	return data, nil
}
func (a *consoleAPI) tasks(r *http.Request) (any, error) {
	list, err := a.db.Tasks(r.URL.Query().Get("project"))
	if err != nil {
		return nil, err
	}
	for i := range list {
		v := &list[i]
		v.Display, err = displayStatus(a.db, v.ID, v.Status)
		if err != nil {
			return nil, err
		}
	}
	return list, nil
}
func (a *consoleAPI) detail(r *http.Request) (any, error) {
	d, err := a.db.ConsoleDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	d.Summary.Display, err = displayStatus(a.db, d.Summary.ID, d.Summary.Status)
	return d, err
}
func (a *consoleAPI) sessionPath(r *http.Request) (string, error) {
	id, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if err != nil {
		return "", &apiError{404, "없는 세션"}
	}
	return a.db.TranscriptPath(r.PathValue("id"), id)
}

func (a *consoleAPI) head(r *http.Request) (any, error) {
	path, err := a.sessionPath(r)
	if err != nil {
		return nil, err
	}
	return session.ReadHead(r.Context(), path)
}

func (a *consoleAPI) entry(r *http.Request) (any, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		return nil, &apiError{404, "없는 항목"}
	}
	path, err := a.sessionPath(r)
	if err != nil {
		return nil, err
	}
	return session.ReadEntry(r.Context(), path, n)
}

func (a *consoleAPI) transcript(r *http.Request) (any, error) {
	task := r.PathValue("id")
	path, err := a.sessionPath(r)
	if err != nil {
		return nil, err
	}
	view, err := session.ReadTranscript(r.Context(), path)
	if err != nil {
		return nil, err
	}
	events, err := a.db.TranscriptEvents(task, path)
	if err != nil {
		return nil, err
	}
	for i := range view.Segments {
		v := &view.Segments[i]
		key := fmt.Sprintf("%d-%d", v.First, v.Last)
		if at := events.Compactions[key]; len(at) > 0 {
			v.RecordedAt = &at[0]
			events.Compactions[key] = at[1:]
		}
	}
	for i := range view.Commands {
		c := &view.Commands[i]
		if ids := events.ShellCalls[c.CallID]; len(ids) > 0 {
			c.EventID = ids[0]
			events.ShellCalls[c.CallID] = ids[1:]
		}
	}
	return view, nil
}
func (a *consoleAPI) diff(r *http.Request) (any, error) {
	query := r.URL.Query()
	piece := query.Get("piece")
	if query.Has("piece") && piece == "" {
		return nil, &apiError{404, "없는 조각"}
	}
	span, err := a.db.DiffRange(r.PathValue("id"), piece)
	if err != nil {
		return nil, err
	}
	file := query.Get("file")
	if file != "" && (!filepath.IsLocal(file) || file == "." || filepath.ToSlash(filepath.Clean(file)) != file) {
		return nil, &apiError{400, "올바르지 않은 파일 경로"}
	}
	var result snapshot.Comparison
	if span.Base != "" && span.End != "" {
		dir := filepath.Join(filepath.Dir(filepath.Dir(span.RunDir)), "internal.git")
		result, err = snapshot.Compare(r.Context(), dir, span.Base, span.End, file)
		if err != nil {
			return nil, err
		}
	}
	out := map[string]any{"base": span.Base, "end": span.End}
	if file != "" {
		out["patch"] = result.Patch
		out["truncated"] = result.Truncated
	} else {
		if result.Files == nil {
			result.Files = []snapshot.FileCount{}
		}
		out["files"] = result.Files
	}
	return out, nil
}
func cursor(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return 0, &apiError{400, "올바르지 않은 사건 또는 결정 번호"}
	}
	return n, nil
}
func (a *consoleAPI) inbox(r *http.Request) (any, error) {
	q := r.URL.Query()
	var before int64
	var err error
	if q.Has("before") {
		before, err = cursor(q.Get("before"))
		if err != nil {
			return nil, err
		}
	}
	return a.db.Inbox(q.Get("project"), q.Get("unread") == "1", before)
}
func (a *consoleAPI) read(r *http.Request) (any, error) {
	var body struct {
		IDs     []int64 `json:"ids"`
		All     bool    `json:"all"`
		Project string  `json:"project"`
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if d.Decode(&body) != nil || !errors.Is(d.Decode(new(any)), io.EOF) || body.All == (body.IDs != nil) || !body.All && body.Project != "" {
		return nil, &apiError{400, "ids 또는 all과 project를 지정하세요"}
	}
	return map[string]bool{"ok": true}, a.db.ReadInbox(body.IDs, body.All, body.Project)
}
