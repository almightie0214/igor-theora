package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// The process peer has a separate ephemeral bearer delivered only on its owned
// pipe. UI/operator sessions cannot call these exception-owner commands.
func (s *LocalAPIServer) connectMaestro(c LocalAPIConfig) error {
	if c.MaestroSession == nil {
		return nil
	}
	session, token, err := NewOperatorCommands(s.runtime.agents.store, s.Origin)
	if err != nil {
		return err
	}
	peer := &LocalAPI{session: session, config: LocalAPIConfig{Project: c.Project, Mutations: true}, routes: map[string]localRoute{}}
	s.maestro = peer
	projection := &maestroProjection{project: c.Project}
	s.handler.config.MaestroQuery = projection.query
	s.runtime.agents.setMaestroQuery(c.Project, projection.query)
	peer.maestroRoutes(s.runtime.root.flow, projection)
	s.prerequisiteRoutes(peer)
	s.investigationRoutes(peer)
	peer.routes["/internal/maestro/repair/assessment"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) { return s.assessConflictRepair(ctx, q) })}
	peer.routes["/internal/maestro/repair/apply"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.ConflictRepairCommand) (any, error) {
		return s.applyMaestroRepair(ctx, c)
	})}
	peer.changed = func() {
		if s.development != nil {
			s.development.signal.wake()
		}
	}
	if err = json.NewEncoder(c.MaestroSession).Encode(struct{ Origin, Project, Bearer string }{s.Origin, string(c.Project), token}); err != nil {
		peer.Close()
		return errors.New("private Maestro peer delivery failed")
	}
	return nil
}

func (s *LocalAPIServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/internal/maestro/") {
		if s.maestro == nil {
			http.Error(w, "Maestro peer unavailable", http.StatusNotFound)
			return
		}
		s.maestro.ServeHTTP(w, r)
		return
	}
	s.handler.ServeHTTP(w, r)
}

func (h *LocalAPI) maestroRoutes(owner flow.Root, projection *maestroProjection) {
	h.routes["/internal/maestro/conflicts"] = localRoute{execute: localCommand(func(ctx context.Context, q struct {
		Project        flow.ProjectKey
		Unacknowledged bool
	}) (any, error) {
		return owner.QueryIntegrationConflicts(ctx, q.Project, q.Unacknowledged)
	})}
	h.routes["/internal/maestro/bundle"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) {
		return owner.QueryBundle(ctx, q.Project, q.Goal, q.Revision)
	})}
	h.routes["/internal/maestro/analysis/request"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.RequestConflictAnalysisCommand) (any, error) {
		return owner.RequestConflictAnalysis(ctx, c)
	})}
	h.routes["/internal/maestro/analysis/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) {
		return owner.QueryConflictAnalysis(ctx, q.Project, q.Command)
	})}
	h.routes["/internal/maestro/observations"] = localRoute{execute: localCommand(func(_ context.Context, c struct {
		Project flow.ProjectKey
		Data    []MaestroObservation
	}) (any, error) {
		projection.set(c.Data)
		return struct{}{}, nil
	})}
}

type maestroProjection struct {
	mu       sync.Mutex
	project  flow.ProjectKey
	observed time.Time
	data     []MaestroObservation
}

func (p *maestroProjection) set(data []MaestroObservation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.observed, p.data = time.Now(), append([]MaestroObservation{}, data...)
}

func (p *maestroProjection) query(_ context.Context, project flow.ProjectKey) ([]MaestroObservation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if project != p.project || p.observed.IsZero() || time.Since(p.observed) > 5*time.Second {
		return nil, errors.New("Maestro observation unavailable")
	}
	return append([]MaestroObservation{}, p.data...), nil
}
