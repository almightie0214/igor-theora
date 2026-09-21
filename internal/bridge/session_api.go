package bridge

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionReconcileCommand struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Task    flow.TaskID
}

type sessionWakeCommand struct {
	Project                 flow.ProjectKey
	Goal                    flow.GoalID
	Task                    flow.TaskID
	CommandID               string
	ResumeStopped           bool
	ExpectedRevision        flow.GraphRevision
	ExpectedScopeRevision   uint64
	ExpectedControlRevision uint64
}

func (h *LocalAPI) developmentRoutes(s *developmentSession) {
	h.sessionObservationRoutes(s)
	h.sessionProcessRoutes(s)
	h.routes["/api/development/query"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) { return s.observe(), nil })}
	h.routes["/api/development/wake"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c sessionWakeCommand) (any, error) {
		if !c.ResumeStopped {
			if c.CommandID != "" || c.ExpectedRevision != (flow.GraphRevision{}) || c.ExpectedScopeRevision != 0 || c.ExpectedControlRevision != 0 {
				return nil, errLocalJSON
			}
			return s.observe(), nil
		}
		current, err := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(c.Project))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err := s.providerWakeReady(ctx, c, current); err != nil {
			return nil, err
		}
		var currentCrew *flow.CrewConfigurationStop
		if err == nil {
			currentCrew = &flow.CrewConfigurationStop{Revision: current.Revision, Digest: [32]byte(current.Digest)}
		}
		return s.rt.root.flow.RequestExecutionWake(ctx, h.flowCaller(), flow.ExecutionWakeCommand{
			Project: c.Project, Goal: c.Goal, Task: c.Task, CommandID: c.CommandID,
			ExpectedRevision: c.ExpectedRevision, ExpectedScopeRevision: c.ExpectedScopeRevision, ExpectedControlRevision: c.ExpectedControlRevision, CurrentCrew: currentCrew, ProviderReady: true,
		})
	})}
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
