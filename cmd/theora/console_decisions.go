package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

type consoleDecisionList struct {
	store.DecisionPage
	Project string `json:"project"`
}

type consoleDecisionItem struct {
	store.DecisionView
	Project string `json:"project"`
}

func consoleDecisionRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/decisions", method: http.MethodGet, shell: true},
		{path: "/api/decisions", method: http.MethodGet, fetchSite: true, serve: consoleServeDecisions},
		{match: consoleDecisionAddress, method: http.MethodGet, fetchSite: true, serve: consoleServeDecision},
	}
}

func consoleDecisionAddress(path string) bool {
	text, ok := strings.CutPrefix(path, "/api/decision/")
	_, valid := consoleDecisionSeq(text)
	return ok && !strings.Contains(text, "/") && valid
}

func consoleServeDecisions(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
	value, err := consoleDecisionRead(r.Context(), target.Path, r.URL.RawQuery, 0)
	consoleJSON(w, value, err, consoleErrorCode(err))
}

func consoleServeDecision(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
	seq, ok := consoleDecisionSeq(strings.TrimPrefix(r.URL.Path, "/api/decision/"))
	if !ok {
		consoleJSON(w, nil, consoleInvalid("decision seq must be a positive decimal integer"), http.StatusBadRequest)
		return
	}
	value, err := consoleDecisionRead(r.Context(), target.Path, r.URL.RawQuery, seq)
	consoleJSON(w, value, err, consoleErrorCode(err))
}

// The handler store can write. Every decision read opens the selected source read-only and closes it.
func consoleDecisionRead(ctx context.Context, project, raw string, seq int64) (value any, err error) {
	id, query, err := consoleDecisionQuery(raw, seq != 0)
	if err != nil {
		return nil, err
	}
	s, source, err := consoleDecisionStore(project, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	if seq == 0 {
		page, listErr := s.DecisionList(ctx, query)
		if listErr != nil {
			return nil, listErr
		}
		return consoleDecisionList{DecisionPage: page, Project: source}, nil
	}
	view, detailErr := s.DecisionDetail(ctx, seq)
	if detailErr != nil {
		return nil, detailErr
	}
	return consoleDecisionItem{DecisionView: view, Project: source}, nil
}

func consoleDecisionStore(project, id string) (*store.Store, string, error) {
	sources := consoleProjectSources(project)
	source, err := sources.resolve(id)
	if err != nil {
		return nil, "", consoleInvalid(err.Error())
	}
	s, err := sources.open(id)
	if err != nil {
		return nil, "", err
	}
	return s, source.ID, nil
}

func consoleDecisionQuery(raw string, detail bool) (string, store.DecisionQuery, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "", store.DecisionQuery{}, consoleInvalid("invalid decision query encoding")
	}
	if err := consoleDecisionKeys(values, detail); err != nil {
		return "", store.DecisionQuery{}, err
	}
	id := ""
	if text, ok := values["project"]; ok {
		id = text[0]
	}
	if detail {
		return id, store.DecisionQuery{}, nil
	}
	query, err := consoleDecisionFilters(values)
	return id, query, err
}

func consoleDecisionKeys(values url.Values, detail bool) error {
	allowed := map[string]bool{"project": true}
	if !detail {
		for _, key := range []string{"goal", "task", "verdict", "q", "page"} {
			allowed[key] = true
		}
	}
	for key, entries := range values {
		if !allowed[key] || len(entries) != 1 {
			return consoleInvalid("unknown or repeated decision query")
		}
	}
	return nil
}

func consoleDecisionFilters(values url.Values) (store.DecisionQuery, error) {
	query := store.DecisionQuery{Page: 1}
	if text, ok := values["page"]; ok {
		page, err := consoleDecisionPage(text[0])
		if err != nil {
			return query, err
		}
		query.Page = page
	}
	if text, ok := values["goal"]; ok && !consoleDecisionSlug(text[0]) {
		return query, consoleInvalid("invalid decision goal")
	}
	if text, ok := values["task"]; ok && !consoleDecisionSlug(text[0]) {
		return query, consoleInvalid("invalid decision task")
	}
	if values.Get("task") != "" && values.Get("goal") == "" {
		return query, consoleInvalid("decision task requires a goal")
	}
	if text, ok := values["verdict"]; ok && !consoleDecisionVerdict(text[0]) {
		return query, consoleInvalid("invalid decision verdict")
	}
	query.Goal, query.Task, query.Verdict, query.Q = values.Get("goal"), values.Get("task"), values.Get("verdict"), values.Get("q")
	return query, nil
}

func consoleDecisionVerdict(text string) bool {
	switch text {
	case "waiting", "running", "ok", "redirect", "error", "unrecorded":
		return true
	default:
		return false
	}
}

// graph.validID is unexported. This is the same registration slug, stricter than taskReference's split.
func consoleDecisionSlug(id string) bool {
	if len(id) < 1 || len(id) > 40 || id[0] == '-' {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func consoleDecisionPage(text string) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || strconv.Itoa(n) != text {
		return 0, consoleInvalid("page must be a positive integer")
	}
	return n, nil
}

func consoleDecisionSeq(text string) (int64, bool) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != text {
		return 0, false
	}
	return n, true
}
