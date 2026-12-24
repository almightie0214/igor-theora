package theora

import (
	"context"
	"net/http"

	"github.com/almightie0214/igor-theora/core/conversation"
)

// planRoutes are how a person reads what the assistant planned, and has another conversation do it.
func (a *consoleAPI) planRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/conversations/{id}/plans/{event}": a.look(byEvent(func(ctx context.Context, id string, event int64) (any, error) {
			return a.conversations.Plan(ctx, id, event)
		})),
		"GET /api/conversations/{id}/plans/{event}/change": a.look(byEvent(func(ctx context.Context, id string, event int64) (any, error) {
			return a.conversations.PlanChange(ctx, id, event)
		})),
		"POST /api/conversations/{id}/asks/{pid}/elsewhere": a.look(func(r *http.Request) (any, error) {
			var b struct{ Comments []conversation.Comment }
			if err := decode(r, &b, 1<<20); err != nil {
				return nil, err
			}
			c, err := a.conversations.StartElsewhere(r.Context(), r.PathValue("id"), r.PathValue("pid"), b.Comments)
			return map[string]string{"id": c.ID}, clientError(err)
		}),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}
