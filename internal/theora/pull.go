package theora

import (
	"context"
	"errors"
	"net/http"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// pullRoutes bring what the worktree of a conversation holds into the folder of its project.
func (a *consoleAPI) pullRoutes(mux *http.ServeMux) {
	type wish struct {
		Sum     string `json:"sum"`     // of the plan that the person saw
		Message string `json:"message"` // for what they have not committed
	}
	act := func(do func(ctx context.Context, id string, w wish) (any, error)) func(*http.Request) (any, error) {
		return a.open(func(r *http.Request) (any, error) {
			var w wish
			if err := decode(r, &w, 64<<10); err != nil {
				return nil, err
			}
			result, err := do(r.Context(), r.PathValue("id"), w)
			if _, overlap := errors.AsType[taskloop.PullOverlap](err); overlap || errors.Is(err, taskloop.ErrPullStale) {
				return nil, &apiError{409, taskloop.ErrPullStale}
			}
			return result, clientError(err)
		})
	}
	for route, fn := range map[string]func(*http.Request) (any, error){
		"GET /api/conversations/{id}/pull": a.look(func(r *http.Request) (any, error) {
			plan, err := a.conversations.PullPlan(r.Context(), r.PathValue("id"))
			return plan, clientError(err)
		}),
		"GET /api/conversations/{id}/pull/last": a.look(func(r *http.Request) (any, error) {
			last, err := a.conversations.LastPull(r.Context(), r.PathValue("id"))
			if last == nil && err == nil {
				last = new(conversation.Pulled)
			}
			return last, clientError(err)
		}),
		"POST /api/conversations/{id}/pull": act(func(ctx context.Context, id string, w wish) (any, error) {
			return a.conversations.Pull(ctx, id, w.Sum)
		}),
		"POST /api/conversations/{id}/pull/merge": act(func(ctx context.Context, id string, w wish) (any, error) {
			return okResult(a.conversations.MergeThenPull(ctx, id, w.Sum, w.Message))
		}),
		"POST /api/conversations/{id}/pull/undo": act(func(ctx context.Context, id string, _ wish) (any, error) {
			return okResult(a.conversations.UndoPull(ctx, id))
		}),
		"POST /api/conversations/{id}/pull/stop": act(func(_ context.Context, id string, _ wish) (any, error) {
			a.conversations.StopPull(id)
			return okResult(nil)
		}),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}
