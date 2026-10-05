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
	peer := &LocalAPI{session: session, config: LocalAPIConfig{Project: c.Project}, routes: map[string]localRoute{}}
	s.maestro = peer
	projection := &maestroProjection{}
	peer.acceptProject = func(project flow.ProjectKey) bool {
		return s.connections != nil && s.connections.handler(project) != nil
	}
	peer.routes["/internal/maestro/projects"] = localRoute{execute: localCommand(func(ctx context.Context, _ localQuery) (any, error) {
		if s.connections == nil {
			return []flow.ProjectKey{c.Project}, nil
		}
		items, err := s.connections.list(ctx)
		projects := []flow.ProjectKey{c.Project}
		for _, item := range items {
			if item.Project != c.Project {
				projects = append(projects, item.Project)
			}
		}
		return projects, err
	})}
	s.handler.config.MaestroQuery = projection.query
	s.runtime.agents.setMaestroQuery(c.Project, projection.query)
	peer.maestroRoutes(s.runtime.root.flow, projection)
	s.investigationRoutes(peer)
	peer.changed = func() {
		s.wakeProjectSessions()
	}
	if err = json.NewEncoder(c.MaestroSession).Encode(struct{ Origin, Project, Bearer string }{s.Origin, string(c.Project), token}); err != nil {
		peer.Close()
		return errors.New("private Maestro peer delivery failed")
	}
	return nil
}

func (s *LocalAPIServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if s.runtime != nil && r.Method == http.MethodPost && !restartReadStream(r.URL.Path) {
		release, admitted := s.runtime.agents.beginActivity()
		if !admitted {
			http.Error(w, "Bridge restart pending", http.StatusServiceUnavailable)
			return
		}
		defer release()
	}
	if strings.HasPrefix(r.URL.Path, "/internal/maestro/") {
		if s.maestro == nil {
			http.Error(w, "Maestro peer unavailable", http.StatusNotFound)
			return
		}
		s.maestro.ServeHTTP(w, r)
		return
	}
	if s.connections == nil || !s.connections.serveHTTP(w, r) {
		s.handler.ServeHTTP(w, r)
	}
}

func (h *LocalAPI) maestroRoutes(owner flow.Root, projection *maestroProjection) {
	h.routes["/internal/maestro/observations"] = localRoute{execute: localCommand(func(_ context.Context, c struct {
		Project flow.ProjectKey
		Data    []MaestroObservation
	}) (any, error) {
		projection.setProject(c.Project, c.Data)
		return struct{}{}, nil
	})}
}

type maestroProjection struct {
	mu       sync.Mutex
	projects map[flow.ProjectKey]maestroProjectObservation
}

type maestroProjectObservation struct {
	observed time.Time
	data     []MaestroObservation
}

func (s *LocalAPIServer) wakeProjectSessions() {
	if s.connections == nil {
		if s.development != nil {
			s.development.signal.wake()
		}
		return
	}
	s.connections.mu.Lock()
	defer s.connections.mu.Unlock()
	for _, session := range s.connections.sessions {
		session.signal.wake()
	}
}

func (p *maestroProjection) setProject(project flow.ProjectKey, data []MaestroObservation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.projects == nil {
		p.projects = make(map[flow.ProjectKey]maestroProjectObservation)
	}
	p.projects[project] = maestroProjectObservation{time.Now(), append([]MaestroObservation{}, data...)}
}

func (p *maestroProjection) query(_ context.Context, project flow.ProjectKey) ([]MaestroObservation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	value, ok := p.projects[project]
	if !ok || time.Since(value.observed) > 5*time.Second {
		return nil, errors.New("Maestro observation unavailable")
	}
	return append([]MaestroObservation{}, value.data...), nil
}
