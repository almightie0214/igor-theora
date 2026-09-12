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
	Intent  string
}

func (h *LocalAPI) developmentRoutes(s *developmentSession) {
	h.sessionRecoveryRoutes(s)
	h.sessionProcessRoutes(s)
	h.sessionPermissionRoutes(s)
	h.routes["/api/development/query"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) { return s.observe(), nil })}
	h.routes["/api/development/wake"] = localRoute{mutation: true, execute: localCommand(func(_ context.Context, _ localQuery) (any, error) { return s.observe(), nil })}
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
	h.routes["/api/development/resume"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.ResumeParkedCommand) (any, error) {
		return s.rt.root.flow.ResumeParked(ctx, c)
	})}
	h.routes["/api/development/reconcile"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c sessionReconcileCommand) (any, error) {
		target, ok := s.integrationTarget(c.Goal, c.Task)
		if !ok {
			return nil, studio.ErrConflict
		}
		intent, err := s.rt.root.flow.QueryIntegrationIntent(ctx, c.Project, c.Intent)
		if err != nil {
			return nil, err
		}
		if intent.Request.Goal != c.Goal || intent.Request.Task != c.Task {
			return nil, studio.ErrConflict
		}
		return s.rt.agents.ReconcileDevelopment(ctx, c.Project, c.Intent, target)
	})}
}

func (h *LocalAPI) sessionRecoveryRoutes(s *developmentSession) {
	h.routes["/api/development/gate/confirm-stopped"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c sessionGateRecoveryCommand) (any, error) {
		if err := s.confirmGateStopped(ctx, c); err != nil {
			return nil, err
		}
		return struct{ Confirmed bool }{true}, nil
	})}
	h.routes["/api/development/triages"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []sessionTriage{}
		for _, t := range s.triages {
			if !t.finished {
				out = append(out, *t)
			}
		}
		return out, nil
	})}
	h.routes["/api/development/triage/confirm"] = localRoute{mutation: true, execute: localCommand(func(_ context.Context, c sessionTriageCommand) (any, error) { return s.confirmTriage(c) })}
	h.routes["/api/development/integration/query"] = localRoute{execute: localCommand(func(ctx context.Context, c sessionReconcileCommand) (any, error) {
		target, ok := s.integrationTarget(c.Goal, c.Task)
		if !ok {
			return nil, studio.ErrConflict
		}
		queue, err := s.rt.root.flow.QueryIntegrationQueue(ctx, target.Key)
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
	h.routes["/api/development/integration/settle"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.SettleIntegrationReservationCommand) (any, error) {
		return s.rt.root.flow.SettleIntegrationReservation(ctx, c)
	})}
	h.routes["/api/development/integration/reenter"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.ReenterIntegrationCommand) (any, error) {
		return s.rt.root.flow.ReenterIntegration(ctx, c)
	})}
}
