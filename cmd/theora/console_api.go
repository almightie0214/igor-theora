package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func uiKnownPath(path string, routes []consoleRoute) bool {
	return len(routes) != 0 || uiUnroutedPath(path)
}

func uiUnroutedPath(path string) bool {
	if consoleWritePath(path) {
		return true
	}
	switch path {
	case "/task/answer", "/task/grant", "/task/retry", "/task/tell", "/goal/close", "/goal/revert":
		return true
	}
	return false
}

func consoleShellPath(path string) bool {
	route, ok := consoleRouteFor(path)
	return ok && route.shell
}

func consoleReadSite(r *http.Request) bool {
	route, ok := consoleRouteFor(r.URL.Path)
	return !ok || route.allowsSite(r)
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
	if !route.allowsSite(r) && !route.owned {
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
