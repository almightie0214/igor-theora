package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/almightie0214/igor-theora/core/store"
)

// ParseQuery errors must not be hidden by Request.URL.Query.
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

// An explicit source uses an owned read-only connection, never a new console or engine connection.
func consoleDetailSource(project, id string) (consoleProjectSource, *store.Store, error) {
	sources := consoleProjectSources(project)
	source, err := sources.resolve(id)
	if err != nil {
		return consoleProjectSource{}, nil, consoleInvalid(err.Error())
	}
	s, err := sources.open(id)
	if err != nil {
		return consoleProjectSource{}, nil, err
	}
	return source, s, nil
}

func consoleDetailStore(project, id string) (*store.Store, error) {
	_, s, err := consoleDetailSource(project, id)
	return s, err
}

func consoleScopedProjectAPI(r *http.Request, s *store.Store, project string, read func(*http.Request, *store.Store, string) (any, error)) (value any, err error, code int) {
	r, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	if explicit {
		var source consoleProjectSource
		source, s, err = consoleDetailSource(project, id)
		if err != nil {
			return nil, err, consoleErrorCode(err)
		}
		project = source.Path
		defer func() {
			err = errors.Join(err, s.Close())
			code = consoleErrorCode(err)
		}()
	}
	value, err = read(r, s, project)
	return value, err, consoleErrorCode(err)
}

func consoleDetailAPI(r *http.Request, s *store.Store, project string, api consoleRouteAPI) (value any, err error, code int) {
	r, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	if r.URL.RawQuery != "" {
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
	value, err, code = api(r, s, project)
	if err == nil {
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

type consoleTarget struct {
	Path  string
	Store *store.Store
	Wake  string
	// Home enumerates other registered projects a host-wide permission must consider.
	Home    string
	signals *consoleSignals
}

// Wake is left empty so it is resolved from the project, not injected.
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

// The project query is not merged into the JSON body or PostForm, so their field checks stay unchanged.
func consoleProjectWrite(w http.ResponseWriter, r *http.Request, target consoleTarget, control *consoleControl, route consoleRoute) {
	request, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		consoleRouteError(w, r, []consoleRoute{route}, err.Error(), http.StatusBadRequest)
		return
	}
	if request.URL.RawQuery != "" {
		consoleRouteError(w, r, []consoleRoute{route}, "unexpected write query parameter", http.StatusBadRequest)
		return
	}
	if explicit {
		if route.noProject {
			consoleRouteError(w, r, []consoleRoute{route}, "engine commands do not accept a project", http.StatusBadRequest)
			return
		}
		source, err := consoleProjectSources(target.Home).resolve(id)
		if err != nil {
			consoleRouteError(w, r, []consoleRoute{route}, err.Error(), http.StatusBadRequest)
			return
		}
		if !source.Current {
			if !route.target {
				consoleRouteError(w, r, []consoleRoute{route}, fmt.Sprintf("project %s is not a write target", source.ID), http.StatusBadRequest)
				return
			}
			target, err = consoleTargetOpen(target.Home, source)
			if err != nil {
				consoleRouteError(w, r, []consoleRoute{route}, err.Error(), http.StatusBadRequest)
				return
			}
			defer func() { _ = target.Store.Close() }()
		}
	}
	// Keep form parsing on the original request so its parsed body is retained.
	r.URL = request.URL
	route.read(w, r, target, control)
}
