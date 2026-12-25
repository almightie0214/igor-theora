package theora

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
)

// rewindRoutes are how a person goes back in a conversation, or on from there in another.
func (a *consoleAPI) rewindRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/conversations/{id}/rewind": a.look(func(r *http.Request) (any, error) {
			seq, err := strconv.Atoi(r.URL.Query().Get("seq"))
			if err != nil {
				return nil, &apiError{400, lang.Errorf("잘못된 말 순번")}
			}
			look, err := a.conversations.LookBack(r.Context(), r.PathValue("id"), seq)
			return look, clientError(err)
		}),
		"POST /api/conversations/{id}/rewind": a.open(func(r *http.Request) (any, error) {
			var b conversation.RewindWish
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			if !slices.Contains([]string{"both", "talk", "files"}, b.What) {
				return nil, &apiError{400, lang.Errorf("되감을 것은 both, talk, files 중 하나여야 함")}
			}
			if b.What == "files" && b.Again {
				return nil, &apiError{400, lang.Errorf("답을 다시 받으려면 대화를 되감아야 함")}
			}
			if b.Model != nil {
				if err := a.chosenModel(r.Context(), b.Model); err != nil {
					return nil, err
				}
			}
			back, err := a.conversations.Rewind(r.Context(), r.PathValue("id"), b)
			return back, movedError(err)
		}),
		"POST /api/conversations/{id}/rewound/{event}/undo": a.open(func(r *http.Request) (any, error) {
			var b struct {
				Files bool `json:"files"` // bring them back too
				Sure  bool `json:"sure"`  // also when they changed since
			}
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			return byEvent(func(ctx context.Context, id string, event int64) (any, error) {
				return map[string]bool{"ok": true}, movedError(a.conversations.UndoRewind(ctx, id, event, b.Files, b.Sure))
			})(r)
		}),
		"POST /api/conversations/{id}/fresh": a.open(func(r *http.Request) (any, error) {
			event, stopped, err := a.conversations.Fresh(r.Context(), r.PathValue("id"))
			return map[string]int64{"event": event, "stopped": int64(stopped)}, clientError(err)
		}),
		"POST /api/conversations/{id}/fork": a.look(func(r *http.Request) (any, error) {
			var b struct {
				Answer int64 `json:"answer"` // its last message that comes along, or none for all
				Apart  bool  `json:"apart"`  // in a worktree of its own
			}
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			id := r.PathValue("id")
			fork, err := "", error(nil)
			if b.Answer == 0 {
				fork, err = a.conversations.Carry(r.Context(), id)
			} else {
				fork, err = a.conversations.Fork(r.Context(), id, b.Answer, b.Apart)
			}
			if err != nil {
				return nil, clientError(err)
			}
			a.publishList(id)
			return map[string]string{"id": fork}, nil
		}),
		"GET /api/conversations/{id}/rewound/{event}": a.look(byEvent(func(ctx context.Context, id string, event int64) (any, error) {
			items, err := a.conversations.Rewound(ctx, id, event)
			return map[string]any{"items": items}, clientError(err)
		})),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// onlyToWhatIsThere refuses what came while another screen went back: it was said to what is gone.
func (a *consoleAPI) onlyToWhatIsThere(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		came, err := a.db.LastEventID()
		if err != nil {
			return nil, err
		}
		return a.open(func(r *http.Request) (any, error) {
			if back, err := a.db.LastRewind(r.PathValue("id")); err != nil || back > came {
				return nil, cmp.Or(err, error(&apiError{409, lang.Errorf("다른 화면에서 대화를 되감아 보내지 않았습니다. 확인하고 다시 보내세요")}))
			}
			return fn(r)
		})(r)
	}
}
