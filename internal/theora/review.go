package theora

import (
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

// reviewRoutes are what a person and a model make of the changes of a conversation.
func (a *consoleAPI) reviewRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/conversations/{id}/review": a.look(func(r *http.Request) (any, error) {
			return a.conversations.ReviewState(r.PathValue("id"))
		}),
		"POST /api/conversations/{id}/review": a.look(a.review),
		"DELETE /api/conversations/{id}/review": a.look(func(r *http.Request) (any, error) {
			at, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("at"))
			if err != nil {
				return nil, clientError(err)
			}
			return okResult(a.conversations.CloseReview(r.PathValue("id"), at))
		}),
		"POST /api/conversations/{id}/review/stop": a.look(func(r *http.Request) (any, error) {
			a.conversations.StopReview(r.PathValue("id"))
			return okResult(nil)
		}),
		"POST /api/conversations/{id}/review/finding": a.look(func(r *http.Request) (any, error) {
			var b struct {
				At    time.Time `json:"at"` // of the review it is in
				N     int       `json:"n"`
				State string    `json:"state"`
			}
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			return map[string]bool{"ok": true}, movedError(a.conversations.SettleFinding(r.PathValue("id"), b.At, b.N, b.State))
		}),
		"POST /api/conversations/{id}/seen": a.look(func(r *http.Request) (any, error) {
			var b struct {
				Path string `json:"path"`
				Sum  string `json:"sum"` // empty: not seen
			}
			if err := decode(r, &b, 64<<10); err != nil {
				return nil, err
			}
			return okResult(a.conversations.Seen(r.PathValue("id"), b.Path, b.Sum))
		}),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) review(r *http.Request) (any, error) {
	var b struct {
		Range string            `json:"range"`
		Model config.ChatTarget `json:"model"`
	}
	if err := decode(r, &b, 4<<10); err != nil {
		return nil, err
	}
	if err := a.checkChatModel(r.Context(), &b.Model); err != nil {
		return nil, err
	}
	b.Model.ContextWindow, b.Model.Thresholds = 0, nil
	return map[string]bool{"ok": true}, movedError(a.conversations.Review(r.Context(), r.PathValue("id"), b.Range, b.Model))
}
