package theora

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

type apiError struct {
	status int
	error
}

func (e *apiError) Unwrap() error { return e.error }

// errorText leaves optional error fields empty on success.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *consoleAPI) respond(w http.ResponseWriter, data any, err error) {
	status := http.StatusOK
	if err != nil {
		status = http.StatusInternalServerError
		if api, ok := errors.AsType[*apiError](err); ok {
			status = api.status
		} else if errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		body := map[string]string{"error": err.Error()}
		if problem, ok := errors.AsType[*provider.SettingError](err); ok {
			status = http.StatusBadRequest
			body["role"] = problem.Role
		}
		data = body
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

type endpoint func(*http.Request) (any, error)

func (a *consoleAPI) jsonHandler(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { data, err := fn(r); a.respond(w, data, err) }
}

var tailHost = regexp.MustCompile(`(?i)^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+ts\.net$`)

func (a *consoleAPI) checkCleanup(r *http.Request) error {
	if a.conversations.Cleaning() {
		return &apiError{http.StatusConflict, lang.Errorf("샌드박스 정리 중입니다. 잠시 뒤에 다시 시도하세요.")}
	}
	// A completed sweep can still have failed to acquire the lock.
	return a.conversations.WaitForFolders(r.Context())
}

func (a *consoleAPI) whenReady(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		if err := a.checkCleanup(r); err != nil {
			return nil, err
		}
		return fn(r)
	}
}

func (a *consoleAPI) routes() http.Handler {
	mux := http.NewServeMux()
	a.conversationRoutes(mux)
	a.worktreeRoutes(mux)
	a.pullRoutes(mux)
	a.pullRequestRoutes(mux)
	a.scheduleRoutes(mux)
	a.terminalRoutes(mux)
	a.pageRoutes(mux)
	a.archiveRoutes(mux)
	a.layoutRoutes(mux)
	a.problemRoutes(mux)
	a.usageRoutes(mux)
	a.spanRoutes(mux)
	a.memoryRoutes(mux)
	a.skillRoutes(mux)
	a.stateRoutes(mux)
	a.voiceSpeechRoutes(mux)
	a.voiceManagedRoutes(mux)
	a.voiceSpeakerRoutes(mux)
	mux.HandleFunc("GET /api/desktop/events", a.desktopEvents)
	mux.HandleFunc("POST /api/desktop/shutdown", a.shutdownConsole)
	routes := map[string]endpoint{
		"POST /api/desktop/login":  func(*http.Request) (any, error) { return a.codes.issue(), nil },
		"GET /api/desktop/work":    func(*http.Request) (any, error) { return a.conversations.AtWork() },
		"POST /api/desktop/update": a.tellUpdate,
		"POST /api/update":         a.askUpdate,
		"POST /api/sandbox/grants/{ticket}": func(r *http.Request) (any, error) {
			err := a.conversations.GrantAccess(r.PathValue("ticket"))
			if err == nil {
				a.settingsChanged()
			}
			return okResult(err)
		},
		"GET /api/health":                               a.health,
		"GET /api/push/key":                             a.pushKey,
		"GET /api/push/notices":                         a.phoneNotices,
		"POST /api/push/subscribe":                      a.subscribePush,
		"POST /api/push/test":                           a.testNotice,
		"POST /api/push/unsubscribe":                    a.unsubscribePush,
		"GET /api/projects":                             a.projects,
		"GET /api/tasks":                                a.listTasks,
		"GET /api/tasks/{id}":                           a.visit(func(r *http.Request) (any, error) { return a.db.ConsoleDetail(r.Context(), r.PathValue("id")) }),
		"GET /api/tasks/{id}/sessions/{sid}/transcript": a.transcript,
		"GET /api/tasks/{id}/sessions/{sid}/reports":    a.reports,
		"GET /api/tasks/{id}/sessions/{sid}/talk":       a.talk,
		"GET /api/tasks/{id}/sessions/{sid}/steps/{at}": a.talkStep,
		"GET /api/tasks/{id}/said":                      a.said,
		"POST /api/tasks/{id}/messages":                 a.tellTask,
		"GET /api/tasks/{id}/file-path":                 a.look(a.filePath),
		"GET /api/tasks/{id}/diff":                      a.diff,
		"POST /api/seen":                                a.seeItems,
		"POST /api/unseen":                              a.unseeItems,
		"POST /api/tasks/{id}/run": func(r *http.Request) (any, error) {
			return map[string]bool{"ok": true}, a.startDetached(r.Context(), r.PathValue("id"))
		},
		"POST /api/tasks/{id}/stop": func(r *http.Request) (any, error) {
			return map[string]bool{"ok": true}, a.signalStop(r.PathValue("id"))
		},

		"GET /api/settings/console":      a.consoleSettings,
		"PUT /api/settings/console":      a.saveConsoleSettings,
		"GET /api/settings/roles":        a.roleSettings,
		"GET /api/settings/auto":         a.autoSettings,
		"PUT /api/settings/auto":         a.saveAuto,
		"PUT /api/settings/roles":        a.saveRoles,
		"POST /api/settings/roles/newer": a.renewModel,
		"GET /api/settings/providers":    a.providerSettings,
		"PUT /api/settings/providers":    a.saveProviders,
		"GET /api/models":                a.models,
		"GET /api/models/used":           a.usedModels,
		"PUT /api/models/used":           a.saveUsedModels,
		"POST /api/models/used/refresh":  a.refreshUsedModels,
		"GET /api/mcp":                   a.listMCP,
		"PUT /api/mcp/{name}":            a.whenReady(a.saveMCP),
		"PUT /api/mcp/{name}/on":         a.turnMCP,
		"DELETE /api/mcp/{name}":         a.whenReady(a.deleteMCP),
		"POST /api/mcp/test":             a.testMCP,
		"POST /api/mcp/import":           a.importMCP,
		"GET /api/mcp/external":          a.externalMCP,
		"POST /api/mcp/external":         a.whenReady(a.takeMCP),
		"POST /api/mcp/{name}/login":     a.whenReady(a.loginMCP),
		"DELETE /api/mcp/{name}/login":   a.cancelLoginMCP,
	}
	a.accountRoutes(mux)
	a.controlRoutes(mux)
	for path, fn := range routes {
		mux.HandleFunc(path, a.jsonHandler(fn))
	}
	mux.HandleFunc("GET /api/events", a.events)
	mux.HandleFunc("GET "+mcpCallback, a.mcpCallbackPage)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != mcpCallback {
			a.serveConsoleFile(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (a *consoleAPI) health(*http.Request) (any, error) {
	data := map[string]any{}
	if a.portErr != nil {
		data["port_error"] = a.portErr.Error()
	}
	a.mu.Lock()
	data["cleaning"] = a.conversations.Cleaning()
	data["last_push_failure"] = a.lastPushFailure
	cleanup, grants := a.conversations.CleanupStatus()
	cleanErr := errors.Join(cleanup, a.retentionErr)
	for _, left := range []map[string]error{a.unarchived, a.unpacked} {
		for _, id := range slices.Sorted(maps.Keys(left)) {
			cleanErr = errors.Join(cleanErr, left[id])
		}
	}
	if cleanErr != nil {
		data["cleanup_error"] = cleanErr.Error()
		data["grants"] = grants
	}
	err := cmp.Or(a.db.NotificationError(), a.watchErr)
	a.mu.Unlock()
	if data["ok"] = err == nil; err != nil {
		data["notification_error"] = err.Error()
	}
	return data, nil
}
func cursor(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return 0, &apiError{400, lang.Errorf("올바르지 않은 사건 또는 결정 번호")}
	}
	return n, nil
}
