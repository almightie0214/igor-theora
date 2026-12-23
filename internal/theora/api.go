package theora

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

type apiError struct {
	status int
	error
}

func (e *apiError) Unwrap() error { return e.error }

// language is read at each use, so a change reaches the next answer.
func (a *consoleAPI) language() lang.Language { return config.Language(a.home) }

func (a *consoleAPI) respond(w http.ResponseWriter, data any, err error) {
	status := http.StatusOK
	if err != nil {
		status = http.StatusInternalServerError
		if api, ok := errors.AsType[*apiError](err); ok {
			status = api.status
		} else if errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		body := map[string]string{"error": a.language().Error(err)}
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
	a.terminalRoutes(mux)
	mux.HandleFunc("GET /api/desktop/events", a.output.stream)
	mux.HandleFunc("POST /api/desktop/shutdown", a.shutdownConsole)
	routes := map[string]endpoint{
		"POST /api/desktop/login": func(*http.Request) (any, error) { return a.codes.issue(), nil },
		"POST /api/sandbox/grants/{ticket}": func(r *http.Request) (any, error) {
			err := a.conversations.GrantAccess(r.PathValue("ticket"))
			if err == nil {
				a.settingsChanged()
			}
			return okResult(err)
		},
		"GET /api/sandbox/settings": func(*http.Request) (any, error) {
			seconds, err := a.db.SandboxIdleSeconds()
			return map[string]int64{"idle_seconds": seconds}, err
		},
		"PUT /api/sandbox/settings": func(r *http.Request) (any, error) {
			var body struct {
				Seconds int64 `json:"idle_seconds"`
			}
			if err := decode(r, &body, 1024); err != nil {
				return nil, err
			}
			if err := a.conversations.SetSandboxIdleSeconds(body.Seconds); err != nil {
				return nil, &apiError{400, err}
			}
			return okResult(nil)
		},
		"GET /api/health":                               a.health,
		"GET /api/push/key":                             a.pushKey,
		"GET /api/push/notices":                         a.phoneNotices,
		"POST /api/push/subscribe":                      a.subscribePush,
		"POST /api/push/unsubscribe":                    a.unsubscribePush,
		"GET /api/projects":                             a.projects,
		"GET /api/tasks":                                a.listTasks,
		"GET /api/tasks/{id}":                           a.open(func(r *http.Request) (any, error) { return a.db.ConsoleDetail(r.Context(), r.PathValue("id")) }),
		"POST /api/tasks/{id}/archive":                  a.whenReady(a.archiveRequest),
		"POST /api/conversations/{id}/archive":          a.whenReady(a.archiveRequest),
		"GET /api/archives":                             a.archives,
		"PUT /api/archives/settings":                    a.archiveSettings,
		"POST /api/archives/delete":                     a.deleteArchives,
		"GET /api/tasks/{id}/sessions/{sid}/transcript": a.transcript,
		"GET /api/tasks/{id}/sessions/{sid}/reports":    a.reports,
		"GET /api/tasks/{id}/file-path":                 a.look(a.filePath),
		"GET /api/tasks/{id}/diff":                      a.diff,
		"POST /api/seen":                                a.seeItems,
		"GET /api/inbox":                                a.inbox,
		"POST /api/inbox/read":                          a.read,
		"POST /api/tasks/{id}/run": func(r *http.Request) (any, error) {
			return map[string]bool{"ok": true}, a.startDetached(r.Context(), r.PathValue("id"))
		},
		"POST /api/tasks/{id}/stop": func(r *http.Request) (any, error) {
			return map[string]bool{"ok": true}, a.signalStop(r.PathValue("id"))
		},

		"GET /api/settings/console":     a.consoleSettings,
		"PUT /api/settings/console":     a.saveConsoleSettings,
		"GET /api/settings/roles":       a.roleSettings,
		"PUT /api/settings/roles":       a.saveRoles,
		"GET /api/settings/providers":   a.providerSettings,
		"PUT /api/settings/providers":   a.saveProviders,
		"GET /api/usage":                a.usageReport,
		"GET /api/models":               a.models,
		"POST /api/models/refresh":      a.refreshModels,
		"GET /api/models/used":          a.usedModels,
		"PUT /api/models/used":          a.saveUsedModels,
		"POST /api/models/used/refresh": a.refreshUsedModels,
		"GET /api/mcp":                  a.listMCP,
		"PUT /api/mcp/{name}":           a.whenReady(a.saveMCP),
		"DELETE /api/mcp/{name}":        a.whenReady(a.deleteMCP),
		"POST /api/mcp/test":            a.testMCP,
		"POST /api/mcp/import":          a.importMCP,
		"POST /api/mcp/{name}/login":    a.whenReady(a.loginMCP),
		"DELETE /api/mcp/{name}/login":  a.cancelLoginMCP,
		"GET /api/skills":               a.listSkills,
		"POST /api/skills":              a.whenReady(a.installSkill),
		"GET /api/skills/external":      a.externalSkills,
		"DELETE /api/skills/{name}":     a.deleteItem(config.SkillKind),
		"PUT /api/skills/{name}":        a.toggleItem(config.SkillKind),
		"PUT /api/plugins/{name}":       a.toggleItem(config.PluginKind),
		"DELETE /api/plugins/{name}":    a.deleteItem(config.PluginKind),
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
	_, err := a.subscription()
	if first := a.db.NotificationError(); first != nil {
		err = first
	}
	data := map[string]any{"ok": err == nil}
	if a.portErr != nil {
		data["port_error"] = a.language().Error(a.portErr)
	}
	a.mu.Lock()
	data["cleaning"] = a.conversations.Cleaning()
	data["last_push_failure"] = a.lastPushFailure
	cleanup, grants := a.conversations.CleanupStatus()
	if cleanErr := errors.Join(cleanup, a.retentionErr); cleanErr != nil {
		data["cleanup_error"] = a.language().Error(cleanErr)
		data["grants"] = grants
	}
	a.mu.Unlock()
	if err != nil {
		data["notification_error"] = a.language().Error(err)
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
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	if body.All == (body.IDs != nil) || !body.All && body.Project != "" {
		return nil, &apiError{400, lang.Errorf("ids 또는 all과 project를 지정하세요")}
	}
	return map[string]bool{"ok": true}, a.db.ReadInbox(body.IDs, body.All, body.Project)
}
