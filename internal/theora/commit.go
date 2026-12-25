package theora

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
)

// commitRoutes are what a person does with the Git of a project.
func (a *consoleAPI) commitRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"POST /api/conversations/{id}/discard": a.look(a.discardChange),
		"GET /api/conversations/{id}/undo": a.look(func(r *http.Request) (any, error) {
			list, err := a.conversations.Undos(r.PathValue("id"))
			return map[string]any{"undos": list}, err
		}),
		"GET /api/conversations/{id}/undo/{n}": a.look(func(r *http.Request) (any, error) {
			n, err := strconv.Atoi(r.PathValue("n"))
			if err != nil {
				return nil, os.ErrNotExist
			}
			back, err := a.conversations.CopyBack(r.Context(), r.PathValue("id"), n)
			return back, clientError(err)
		}),
		"POST /api/conversations/{id}/undo/{n}": a.look(a.undoDiscard),
		"POST /api/conversations/{id}/stage": a.look(func(r *http.Request) (any, error) {
			var b conversation.Staging
			if err := decode(r, &b, 64<<10); err != nil {
				return nil, err
			}
			return map[string]bool{"ok": true}, movedError(a.conversations.Stage(r.Context(), r.PathValue("id"), b))
		}),
		"GET /api/conversations/{id}/commit": a.look(func(r *http.Request) (any, error) {
			last, err := a.conversations.LastCommit(r.Context(), r.PathValue("id"))
			return last, clientError(err)
		}),
		"POST /api/conversations/{id}/commit": a.look(func(r *http.Request) (any, error) {
			var b conversation.CommitWish
			if err := decode(r, &b, 256<<10); err != nil {
				return nil, err
			}
			end, err := a.conversations.Commit(r.Context(), r.PathValue("id"), b)
			return end, movedError(err)
		}),
		"POST /api/conversations/{id}/commit/stop": a.look(onID(a.conversations.StopCommit)),
		"POST /api/conversations/{id}/commit/message": a.look(func(r *http.Request) (any, error) {
			var b struct {
				Amend bool `json:"amend"`
			}
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			text, err := a.conversations.CommitMessage(r.Context(), r.PathValue("id"), b.Amend)
			return map[string]string{"text": text}, clientError(err)
		}),
		"GET /api/conversations/{id}/diff-tool": a.look(func(r *http.Request) (any, error) {
			name, err := a.conversations.DiffTool(r.Context(), r.PathValue("id"))
			return map[string]string{"tool": name}, clientError(err)
		}),
		"POST /api/projects/branch": a.switchBranch,
		"GET /api/projects/push": func(r *http.Request) (any, error) {
			dir, err := repoOf(r)
			if err != nil {
				return nil, err
			}
			var state struct {
				Push *conversation.Outgoing `json:"push,omitempty"`
				conversation.GitState
			}
			state.Push, state.GitState, err = a.conversations.Outgoing(r.Context(), dir)
			return state, clientError(err)
		},
		"POST /api/projects/push": func(r *http.Request) (any, error) {
			var b conversation.PushWish
			if err := decode(r, &b, 64<<10); err != nil {
				return nil, err
			}
			end, err := a.conversations.Push(r.Context(), b)
			return end, movedError(err)
		},
		"POST /api/projects/push/stop": func(r *http.Request) (any, error) {
			var b struct {
				Repo string `json:"repo"`
			}
			if err := decode(r, &b, 64<<10); err != nil {
				return nil, err
			}
			return map[string]bool{"ok": true}, clientError(a.conversations.StopPush(b.Repo))
		},
		"POST /api/projects/receive": func(r *http.Request) (any, error) {
			var b struct {
				Repo   string `json:"repo"`
				Branch string `json:"branch"`
			}
			if err := decode(r, &b, 64<<10); err != nil {
				return nil, err
			}
			end, err := a.conversations.Receive(r.Context(), b.Repo, b.Branch)
			return end, movedError(err)
		},
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) switchBranch(r *http.Request) (any, error) {
	var b struct {
		Repo   string `json:"repo"`
		Name   string `json:"name"`
		Create bool   `json:"create"`
	}
	if err := decode(r, &b, 64<<10); err != nil {
		return nil, err
	}
	busy, err := a.conversations.SwitchBranch(r.Context(), b.Repo, b.Name, b.Create)
	return map[string]any{"busy": busy}, clientError(err)
}

func (a *consoleAPI) discardChange(r *http.Request) (any, error) {
	var b conversation.Discard
	if err := decode(r, &b, 64<<10); err != nil {
		return nil, err
	}
	n, err := a.conversations.Discard(r.Context(), r.PathValue("id"), b)
	return map[string]int{"undo": n}, movedError(err)
}
func (a *consoleAPI) undoDiscard(r *http.Request) (any, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return nil, os.ErrNotExist
	}
	var b struct {
		Sure bool `json:"sure"` // also when the project changed since
	}
	if err := decode(r, &b, 1<<10); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, movedError(a.conversations.Undo(r.Context(), r.PathValue("id"), n, b.Sure))
}

// movedError tells a screen that what it shows changed meanwhile apart from what cannot be done.
func movedError(err error) error {
	if _, loose := errors.AsType[conversation.NotHeldError](err); loose || slices.ContainsFunc([]error{conversation.ErrStale, conversation.ErrChangedAgain, conversation.ErrChangedSinceUndo, conversation.ErrNewWord, conversation.ErrWordsChanging, store.ErrWordGone}, func(moved error) bool { return errors.Is(err, moved) }) {
		return &apiError{409, err}
	}
	return clientError(err)
}
