package bridge

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionReconcileCommand struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Task    flow.TaskID
}

func (h *LocalAPI) developmentRoutes(s *developmentSession) {
	h.metadataSession = s
	h.sessionObservationRoutes(s)
	h.sessionProcessRoutes(s)
	h.routes["/api/development/query"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) { return s.observe(), nil })}
	h.routes["/api/development/wake"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) { return s.observe(), nil })}
}

func (h *LocalAPI) sessionObservationRoutes(s *developmentSession) {
	h.routes["/api/development/gates"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []sessionGate{}
		for _, gate := range s.gates {
			if !gate.finished {
				out = append(out, *gate)
			}
		}
		slices.SortFunc(out, func(a, b sessionGate) int {
			if a.Run < b.Run {
				return -1
			}
			if a.Run > b.Run {
				return 1
			}
			return 0
		})
		return out, nil
	})}
	h.routes["/api/development/integration/query"] = localRoute{execute: localCommand(func(ctx context.Context, c sessionReconcileCommand) (any, error) {
		target, ok := s.integrationTarget(c.Goal, c.Task)
		if !ok {
			return nil, studio.ErrConflict
		}
		queue, err := s.rt.root.flow.QueryIntegrationQueue(ctx, target.RepositoryRefKey)
		if err != nil {
			return nil, err
		}
		out := []flow.IntegrationEntry{}
		for _, entry := range queue {
			if entry.Project == c.Project && entry.Goal == c.Goal && entry.Task == c.Task {
				out = append(out, entry)
			}
		}
		return out, nil
	})}
}
