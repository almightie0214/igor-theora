package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func uiKnownPath(path string, routes []consoleRoute) bool {
	return len(routes) != 0 || uiUnroutedPath(path)
}

func uiUnroutedPath(path string) bool {
	if _, ok := designAddress(path, "/api/design/stream/"); ok {
		return true
	}
	if consolePage(path) || consoleWritePath(path) || path == "/manifest.webmanifest" || path == "/push-worker.js" || consoleAppIconSize(path) != 0 {
		return true
	}
	if strings.HasPrefix(path, "/static/") {
		return consoleStaticKnown(consoleFiles, path)
	}
	switch path {
	case "/api/push", "/api/notices", "/api/assistant/avatar", "/api/mcp", "/visual", "/api/projects", "/api/project-board", "/api/project-done", "/api/project/inspect", "/api/project/folders", "/api/compare", "/api/compare/candidates", "/api/design", "/events", "/run", "/api/quotas", "/api/settings", "/api/settings/models", "/api/settings/cache", "/task/answer", "/task/grant", "/task/retry", "/task/tell", "/goal/close", "/goal/revert":
		return true
	}
	return consoleResourcePath(path)
}

func consoleResourcePath(path string) bool {
	if compareReportPath(path, "/api/compare/report/") {
		return true
	}
	if _, ok := designAddress(path, "/api/design/"); ok {
		return true
	}
	if _, ok := designAddress(path, "/api/design/attachment/"); ok {
		return true
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if parts[0] == "api" {
		return len(parts) == 4 && parts[1] == "log"
	}
	if parts[0] == "log" {
		return len(parts) == 3
	}
	if parts[0] == "status" {
		return len(parts) == 1 || len(parts) == 2 && parts[1] != ""
	}
	return false
}

func consolePage(path string) bool {
	switch path {
	case "/compare", "/design", "/projects", "/settings", "/settings/accounts", "/settings/mcp", "/settings/chat", "/settings/roles", "/settings/notify", "/settings/execution", "/settings/theme":
		return true
	}
	_, design := designAddress(path, "/design/")
	return design || compareReportPath(path, "/compare/report/")
}

func consoleShellPath(path string) bool {
	if route, ok := consoleRouteFor(path); ok {
		return route.shell
	}
	return consolePage(path)
}

func consoleRead(w http.ResponseWriter, r *http.Request, s *store.Store, project string) bool {
	if route, ok := consoleRouteFor(r.URL.Path); ok {
		route.read(w, r, consoleTarget{Path: project, Store: s}, nil)
		return true
	}
	if consoleAppAsset(w, r) {
		return true
	}
	path := r.URL.Path
	if path == "/static/lang.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(consoleLanguageModule(lang.Current()))
		return true
	}
	if strings.HasPrefix(path, "/static/") {
		consoleServeStatic(w, r, consoleFiles)
		return true
	}
	if path == "/visual" || consolePage(path) {
		name, media := "index.html", "text/html; charset=utf-8"
		if path == "/visual" {
			name = "visual.html"
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:")
		}
		consoleAsset(w, r, project, name, media)
		return true
	}
	if !strings.HasPrefix(path, "/api/") {
		return false
	}
	if !consoleReadSite(r) {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), http.StatusForbidden)
		return true
	}
	if path == "/api/assistant/avatar" {
		consoleAssistantAvatar(w, r, project)
		return true
	}
	if path == "/api/design" || strings.HasPrefix(path, "/api/design/") {
		consoleDesignRead(w, r, s, project)
		return true
	}
	value, err, code := consoleAPI(r, s, project)
	consoleJSON(w, value, err, code)
	return true
}

func consoleReadSite(r *http.Request) bool {
	if route, ok := consoleRouteFor(r.URL.Path); ok {
		return route.allowsSite(r)
	}
	path, site := r.URL.Path, r.Header.Get("Sec-Fetch-Site")
	protected := path == "/api/push" || path == "/api/notices" || path == "/api/design" || strings.HasPrefix(path, "/api/design/") || path == "/api/assistant/avatar" || path == "/api/mcp" || path == "/api/settings" || path == "/api/settings/models" || path == "/api/settings/cache" || path == "/api/project/inspect" || path == "/api/project/folders"
	return !protected || site == "" || site == "same-origin" || site == "none"
}

func consoleServeRoute(w http.ResponseWriter, r *http.Request, routes []consoleRoute, target consoleTarget, control *consoleControl) bool {
	for _, route := range routes {
		if route.method == r.Method {
			route.read(w, r, target, control)
			return true
		}
	}
	return false
}

func (route consoleRoute) read(w http.ResponseWriter, r *http.Request, target consoleTarget, control *consoleControl) {
	if !route.allowsSite(r) {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), http.StatusForbidden)
		return
	}
	if route.serve != nil {
		route.serve(w, r, target, control)
		return
	}
	if route.shell {
		consoleAsset(w, r, target.Path, "index.html", "text/html; charset=utf-8")
		return
	}
	value, err, code := consoleReadAPI(r, target.Store, target.Path, route.api, route.detail)
	consoleJSON(w, value, err, code)
}

func (route consoleRoute) allowsSite(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return !route.fetchSite || site == "" || site == "same-origin" || site == "none"
}

func consoleRouteResult(value any, err error) (any, error, int) {
	return value, err, consoleErrorCode(err)
}

func consoleJSON(w http.ResponseWriter, value any, err error, code int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		value = consoleRow{"error": strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error())}
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func consoleAPI(r *http.Request, s *store.Store, project string) (any, error, int) {
	if route, ok := consoleRouteFor(r.URL.Path); ok && route.api != nil {
		return consoleReadAPI(r, s, project, route.api, route.detail)
	}
	return consoleReadAPI(r, s, project, consoleCurrentAPI, consoleDetailPath(r.URL.Path))
}

func consoleReadAPI(r *http.Request, s *store.Store, project string, api consoleRouteAPI, detail bool) (value any, err error, code int) {
	for attempt := 0; attempt < 3; attempt++ {
		if detail {
			value, err, code = consoleDetailAPI(r, s, project, api)
		} else {
			value, err, code = api(r, s, project)
		}
		if !errors.Is(err, store.ErrExecutionGeneration) {
			break
		}
	}
	return value, err, code
}

func consoleCurrentAPI(r *http.Request, s *store.Store, project string) (any, error, int) {
	if r.URL.Path == "/api/compare" || r.URL.Path == "/api/compare/candidates" || compareReportPath(r.URL.Path, "/api/compare/report/") {
		return consoleCompareAPI(r, s, time.Now())
	}
	return consoleListedAPI(r, s, project)
}

func consoleListedAPI(r *http.Request, s *store.Store, project string) (any, error, int) {
	var value any
	var err error
	switch r.URL.Path {
	case "/api/projects", "/api/project-board", "/api/project-done":
		return consoleProjectAPI(r, project)
	case "/api/project/inspect":
		return projectInspectAPI(r)
	case "/api/project/folders":
		return projectFoldersAPI(r)
	case "/api/quotas":
		value, err = consoleQuotas(r.Context(), project)
	case "/api/settings":
		value, err = consoleSettingsView(r.Context(), s, project, time.Now(), r.URL.Query().Get("profiles") == "1")
	case "/api/mcp":
		value, err = consoleMCP(project)
	case "/api/settings/models":
		value, err = (&consoleControl{home: project, models: consoleModels}).settingsModels(r.Context())
	default:
		return consoleResourceAPI(r, s)
	}
	return value, err, consoleErrorCode(err)
}

func consoleResourceAPI(r *http.Request, s *store.Store) (any, error, int) {
	if r.URL.Path == "/api/settings/cache" {
		value, err := consoleCacheAPI(r.Context(), s, r.URL.RawQuery)
		return value, err, consoleErrorCode(err)
	}
	var value any
	var err error
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	if len(parts) != 3 || parts[0] != "log" {
		return nil, errors.New("not found"), 404
	}
	if _, detail := r.URL.Query()["event"]; detail {
		value, err = consoleLogDetail(r, s)
	} else {
		value, err = consoleLog(r, s)
	}
	return value, err, consoleErrorCode(err)
}

func consoleErrorCode(err error) int {
	if err == nil {
		return 200
	}
	if errors.Is(err, store.ErrExecutionGeneration) {
		return 409
	}
	var invalid *consoleInputError
	if errors.As(err, &invalid) || errors.Is(err, store.ErrTaskNotFound) {
		return 400
	}
	if errors.Is(err, store.ErrEventNotFound) || errors.Is(err, store.ErrGoalNotFound) {
		return 404
	}
	return 500
}

type consoleInputError struct{ error }

func consoleInvalid(text string) error { return &consoleInputError{errors.New(text)} }
