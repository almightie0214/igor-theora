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
	if explicit {
		source, err := consoleProjectSources(project).resolve(id)
		if err != nil {
			uiRequestError(w, r, err.Error(), http.StatusBadRequest)
			return
		}
		if !source.Current {
			uiRequestError(w, r, fmt.Sprintf("project %s is read-only", source.ID), http.StatusForbidden)
			return
		}
	}
	// Keep form parsing on the original request so its parsed body is retained.
	r.URL = request.URL
	if consoleWritePath(r.URL.Path) {
		control.write(w, r, s)
	} else {
		uiWrite(w, r, s, wake)
	}
}
