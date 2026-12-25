package theora

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
)

// findRoutes serves what was said in the conversations: finding it, the stars on it, and a look at it from outside.
func (a *consoleAPI) findRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/find":                       a.findSaid,
		"GET /api/stars":                      a.stars,
		"PUT /api/conversations/{id}/stars":   a.look(a.star),
		"GET /api/conversations/{id}/matches": a.look(a.matches),
		"GET /api/conversations/{id}/around": func(r *http.Request) (any, error) {
			event, err := number(r, "event")
			if err != nil {
				return nil, err
			}
			defer a.holdItem(r.PathValue("id"), true)()
			return a.conversations.Around(r.Context(), r.PathValue("id"), event, r.URL.Query().Get("q"))
		},
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func number(r *http.Request, name string) (int64, error) {
	n, err := strconv.ParseInt(cmp.Or(r.URL.Query().Get(name), "0"), 10, 64)
	return n, clientError(err)
}

// excerpts gathers from several conversations. One that cannot be read says so beside what the others gave.
func (a *consoleAPI) excerpts(r *http.Request, ids []string, limit int, read func(id string) ([]conversation.Excerpt, error)) map[string]any {
	found := []conversation.Excerpt{}
	var failed lang.List
	for _, id := range ids {
		if len(found) >= limit || r.Context().Err() != nil {
			break
		}
		// An archive that is being made or opened moves the words.
		release := a.holdItem(id, true)
		list, err := read(id)
		release()
		if err != nil {
			failed = append(failed, lang.Errorf("%s 대화를 읽지 못했습니다: %w", id, err))
		}
		found = append(found, list...)
	}
	result := map[string]any{"found": found[:min(len(found), limit)]}
	if len(failed) > 0 {
		result["error"] = a.language().Error(failed)
	}
	return result
}

// findSaid finds words in what was said, at most two places in one conversation, the conversations with the latest answer first or with made the newest.
func (a *consoleAPI) findSaid(r *http.Request) (any, error) {
	q := r.URL.Query()
	limit, err := number(r, "limit")
	if err != nil || strings.TrimSpace(q.Get("q")) == "" || limit < 1 {
		return nil, &apiError{400, lang.Errorf("찾을 말과 1 이상의 limit이 필요합니다")}
	}
	list, err := a.conversations.List()
	if err != nil {
		return nil, err
	}
	if q.Has("made") {
		slices.SortStableFunc(list, func(x, y conversation.ListEntry) int { return cmp.Compare(y.CreatedAt, x.CreatedAt) })
	}
	var ids []string
	for _, c := range list {
		project := c.Project
		if c.Playground {
			project = ""
		}
		if q.Has("project") && project != q.Get("project") || q.Has("archived") && !c.Archived || q.Has("waiting") && c.Attention.State != "wait" {
			continue
		}
		ids = append(ids, c.ID)
	}
	return a.excerpts(r, ids, int(limit), func(id string) ([]conversation.Excerpt, error) {
		return a.conversations.Find(r.Context(), id, q.Get("q"), 2)
	}), nil
}

// stars lists the starred messages, the latest first.
func (a *consoleAPI) stars(r *http.Request) (any, error) {
	ids, err := a.db.Starred()
	if err != nil {
		return nil, err
	}
	const all = 1 << 30
	result := a.excerpts(r, ids, all, func(id string) ([]conversation.Excerpt, error) {
		return a.conversations.Stars(r.Context(), id, r.URL.Query().Get("q"))
	})
	slices.SortFunc(result["found"].([]conversation.Excerpt), func(x, y conversation.Excerpt) int { return cmp.Compare(y.Event, x.Event) })
	return result, nil
}

func (a *consoleAPI) star(r *http.Request) (any, error) {
	var b struct {
		Events []int64 `json:"events"`
		On     bool    `json:"on"`
	}
	if err := decode(r, &b, 1<<16); err != nil {
		return nil, err
	}
	return okResult(a.db.Star(r.PathValue("id"), b.Events, b.On))
}

// matches counts the places in the part of a conversation the screen has not loaded.
func (a *consoleAPI) matches(r *http.Request) (any, error) {
	before, err := number(r, "before")
	if err != nil {
		return nil, err
	}
	n, err := a.conversations.Matches(r.Context(), r.PathValue("id"), r.URL.Query().Get("q"), before)
	return map[string]int{"count": n}, err
}
