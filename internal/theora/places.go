package theora

import (
	"net/http"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// placeRoutes serves where conversations go in the list: the pinned, the labels, the person's own order, and what is put off.
func (a *consoleAPI) placeRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"PUT /api/conversations/{id}/snooze": a.look(a.snooze),
		"PUT /api/places": a.placed(func(r *http.Request) (any, error) {
			var b struct {
				IDs []string `json:"ids"`
				store.Placing
			}
			if err := decode(r, &b, 1<<20); err != nil {
				return nil, err
			}
			return okResult(a.db.PlaceConversations(b.IDs, b.Placing))
		}),
		"GET /api/labels": func(*http.Request) (any, error) { return a.db.Labels() },
		"POST /api/labels": func(r *http.Request) (any, error) {
			var l store.Label
			if err := decode(r, &l, 4096); err != nil {
				return nil, err
			}
			l, err := a.db.AddLabel(l.Name)
			return l, clientError(err)
		},
		// What a deleted label was on comes back with it when the person undoes that.
		"DELETE /api/labels/{id}": a.placed(func(r *http.Request) (any, error) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil {
				return nil, clientError(err)
			}
			ids, err := a.db.DeleteLabel(id)
			return itemList{ids}, err
		}),
		"PUT /api/labels": a.placed(func(r *http.Request) (any, error) {
			var b struct {
				store.Label
				itemList
			}
			if err := decode(r, &b, 1<<20); err != nil {
				return nil, err
			}
			return okResult(a.db.PutLabelBack(b.Label, b.IDs))
		}),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// placed has every screen read the list again after a change of it.
func (a *consoleAPI) placed(change endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		value, err := change(r)
		if err == nil {
			a.publishList("")
		}
		return value, err
	}
}

func (a *consoleAPI) snooze(r *http.Request) (any, error) {
	var b struct{ Until string }
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	if _, err := time.Parse(time.RFC3339, b.Until); err != nil && b.Until != "" && b.Until != "answer" {
		return nil, &apiError{400, lang.Errorf("다시 볼 때가 올바르지 않습니다")}
	}
	return okResult(a.conversations.Snooze(r.PathValue("id"), b.Until))
}
