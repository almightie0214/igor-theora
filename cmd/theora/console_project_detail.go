package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

// Split the source before passing the remaining query to the resource's strict
// parser. ParseQuery errors must not be hidden by Request.URL.Query.
func consoleDetailRequest(r *http.Request) (*http.Request, string, bool, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, "", false, consoleInvalid(err.Error())
	}
	values, explicit := query["project"]
	if explicit && len(values) != 1 {
		return nil, "", false, consoleInvalid("project must occur once")
	}
	id := query.Get("project")
	query.Del("project")
	copyURL := *r.URL
	copyURL.RawQuery = query.Encode()
	copyRequest := *r
	copyRequest.URL = &copyURL
	return &copyRequest, id, explicit, nil
}

func consoleDetailPath(path string) bool {
	return strings.HasPrefix(path, "/api/task/") || strings.HasPrefix(path, "/api/goal/") || strings.HasPrefix(path, "/api/log/")
}

// The original console connection remains the default. Explicit sources use
// owned read-only connections, never a new consoleControl or engine connection.
func consoleDetailStore(project, id string) (*store.Store, error) {
	sources := consoleProjectSources(project)
	if _, err := sources.resolve(id); err != nil {
		return nil, consoleInvalid(err.Error())
	}
	return sources.open(id)
}

func consoleProjectDetailAPI(r *http.Request, s *store.Store, project string) (value any, err error, code int) {
	r, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	if !strings.HasPrefix(r.URL.Path, "/api/log/") && r.URL.RawQuery != "" {
		return nil, consoleInvalid("unexpected detail query parameter"), http.StatusBadRequest
	}
	if explicit {
		s, err = consoleDetailStore(project, id)
		if err != nil {
			return nil, err, consoleErrorCode(err)
		}
		defer func() {
			err = errors.Join(err, s.Close())
			code = consoleErrorCode(err)
		}()
	}
	value, err, code = consoleResourceAPI(r, s)
	if err == nil && !strings.HasPrefix(r.URL.Path, "/api/log/") {
		source, failure := consoleProjectSources(project).resolve(id)
		if failure != nil {
			return nil, failure, consoleErrorCode(failure)
		}
		row := value.(consoleRow)
		row["project"] = source.ID
		if rows, ok := row["tasks"].([]consoleRow); ok {
			for _, task := range rows {
				task["project"] = source.ID
			}
		}
	}
	return value, err, code
}

func consoleProjectRawLog(r *http.Request, s *store.Store, project string) (text string, err error) {
	r, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		return "", err
	}
	a, err := uiLogArguments(r)
	if err != nil {
		return "", err
	}
	if explicit {
		s, err = consoleDetailStore(project, id)
		if err != nil {
			return "", err
		}
		defer func() { err = errors.Join(err, s.Close()) }()
	}
	var output strings.Builder
	_, err = logOutput(r.Context(), s, a, &output)
	return output.String(), err
}

// consoleTarget is the project one write request changes: the path, the store
// the request writes, and the engine endpoint its wake reaches. The console's
// own project fills it when the request names no source.
type consoleTarget struct {
	Path  string
	Store *store.Store
	Wake  string
	// Home is the console's own project path, used to enumerate the other
	// registered projects a host-wide permission must consider.
	Home string
}

// consoleTargetPath reports whether a write changes one project's database or
// engine, which lets the request name that project. The other writes change
// shared settings, accounts, the console process or the registration list, so
// they always act on the console's own project.
func consoleTargetPath(path string) bool {
	if strings.HasPrefix(path, "/design/") {
		return true
	}
	switch path {
	case "/task/answer", "/task/tell", "/task/retry", "/task/grant", "/goal/close", "/goal/add",
		"/task/approve_run", "/compare/add", "/retro/run", "/run/control", "/run/goal", "/inbox/dismiss",
		"/engine/start", "/engine/stop", "/engine/reload":
		return true
	}
	return false
}

// consoleTargetOpen opens the requested project's own database for this one
// write; the returned target wakes that project's engine because its wake is
// resolved from the project rather than injected. The execution contract is
// not checked here: only /execution requires it.
func consoleTargetOpen(home string, source consoleProjectSource) (consoleTarget, error) {
	path, err := consoleProjectDatabase(source.Path)
	if err != nil {
		return consoleTarget{}, consoleInvalid(err.Error())
	}
	s, err := store.Open(path)
	if err != nil {
		return consoleTarget{}, consoleInvalid(fmt.Sprintf("project %s cannot be written: %v", source.ID, err))
	}
	return consoleTarget{Path: source.Path, Store: s, Wake: "", Home: home}, nil
}

// All POST paths share this boundary; the query is not merged into either the
// JSON object or PostForm, whose existing field validation remains unchanged.
func consoleProjectWrite(w http.ResponseWriter, r *http.Request, s *store.Store, project, wake string, control *consoleControl) {
	if r.URL.Path == "/execution" {
		consoleExecutionWriteView(w, r, control)
		return
	}
	request, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		uiRequestError(w, r, err.Error(), http.StatusBadRequest)
		return
	}
	if request.URL.RawQuery != "" {
		uiRequestError(w, r, "unexpected write query parameter", http.StatusBadRequest)
		return
	}
	target := consoleTarget{Path: project, Store: s, Wake: wake, Home: project}
	if explicit {
		source, err := consoleProjectSources(project).resolve(id)
		if err != nil {
			uiRequestError(w, r, err.Error(), http.StatusBadRequest)
			return
		}
		if !source.Current {
			if !consoleTargetPath(request.URL.Path) {
				uiRequestError(w, r, fmt.Sprintf("project %s is not a write target", source.ID), http.StatusBadRequest)
				return
			}
			target, err = consoleTargetOpen(project, source)
			if err != nil {
				uiRequestError(w, r, err.Error(), http.StatusBadRequest)
				return
			}
			defer func() { _ = target.Store.Close() }()
		}
	}
	// Keep form parsing on the original request so its parsed body is retained.
	r.URL = request.URL
	if consoleWritePath(r.URL.Path) {
		control.write(w, r, target)
	} else {
		control.uiWrite(w, r, target)
	}
}
