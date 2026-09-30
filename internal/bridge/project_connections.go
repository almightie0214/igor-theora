package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

var errProjectFolder = errors.New("project folder unavailable")

// Bridge owns folder associations, never Flow/Crew/Studio lifecycle tables.
type projectConnection struct {
	Project                    flow.ProjectKey
	Name, Path, SourceIdentity string
	Development                *ProjectDevelopmentConfig
}

type projectConnections struct {
	setupMu  sync.Mutex
	mu       sync.Mutex
	server   *LocalAPIServer
	ctx      context.Context
	defaults LocalAPIConfig
	apis     map[flow.ProjectKey]*LocalAPI
	sessions map[flow.ProjectKey]*developmentSession
	closed   bool
}

func (s *LocalAPIServer) initializeProjectConnections(ctx context.Context, defaults LocalAPIConfig) error {
	defaults.MaestroQuery = s.handler.config.MaestroQuery
	_, err := s.runtime.database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS bridge_project_connections (
		project TEXT PRIMARY KEY, path TEXT NOT NULL UNIQUE, record BLOB NOT NULL, opened TEXT NOT NULL)`)
	if err != nil {
		return err
	}
	p := &projectConnections{server: s, ctx: ctx, defaults: defaults, apis: map[flow.ProjectKey]*LocalAPI{defaults.Project: s.handler}, sessions: make(map[flow.ProjectKey]*developmentSession)}
	if s.development != nil {
		p.sessions[defaults.Project] = s.development
	}
	s.connections = p
	if defaults.Development != nil {
		seed := projectConnection{Project: defaults.Project, Name: filepath.Base(defaults.Development.GitRepository), Path: defaults.Development.GitRepository, Development: defaults.Development}
		if err = p.registerSeed(ctx, seed); err != nil {
			return err
		}
	}
	items, err := p.list(ctx)
	if err != nil {
		return err
	}
	for _, record := range items {
		_, identity, identityErr := canonicalProjectFolder(ctx, record.Path)
		if identityErr == nil && identity == record.SourceIdentity {
			_ = p.attach(ctx, record)
		}
	}
	return nil
}

func (p *projectConnections) registerSeed(ctx context.Context, seed projectConnection) error {
	prior, err := p.lookup(ctx, seed.Path, "")
	if err == nil {
		identity, identityErr := studio.ObserveSourceRepositoryIdentity(ctx, seed.Path)
		if identityErr != nil || prior.SourceIdentity != identity || prior.Project != seed.Project || prior.Development.IntegrationGitTarget != seed.Development.IntegrationGitTarget {
			return errProjectFolder
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	seed.SourceIdentity, err = studio.ObserveSourceRepositoryIdentity(ctx, seed.Path)
	if err != nil {
		return err
	}
	return p.persist(ctx, seed)
}

func (p *projectConnections) lookup(ctx context.Context, path string, project flow.ProjectKey) (projectConnection, error) {
	var record projectConnection
	var raw []byte
	err := p.server.runtime.database.QueryRowContext(ctx, `SELECT record FROM bridge_project_connections WHERE path=? OR project=?`, path, project).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &record)
	}
	return record, err
}

func (p *projectConnections) list(ctx context.Context) ([]projectConnection, error) {
	rows, err := p.server.runtime.database.QueryContext(ctx, `SELECT record FROM bridge_project_connections ORDER BY opened DESC, project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []projectConnection{}
	for rows.Next() {
		var raw []byte
		var item projectConnection
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (p *projectConnections) persist(ctx context.Context, record projectConnection) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	result, err := p.server.runtime.database.ExecContext(ctx, `INSERT INTO bridge_project_connections(project,path,record,opened) VALUES(?,?,?,?)
		ON CONFLICT(project) DO UPDATE SET opened=excluded.opened WHERE path=excluded.path AND record=excluded.record`, record.Project, record.Path, raw, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return errProjectFolder
	}
	return err
}

func (p *projectConnections) handler(project flow.ProjectKey) *LocalAPI {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.apis[project]
}

func (s *LocalAPIServer) projectDevelopment(project flow.ProjectKey) *developmentSession {
	if s.connections == nil {
		return s.development
	}
	s.connections.mu.Lock()
	defer s.connections.mu.Unlock()
	return s.connections.sessions[project]
}

func (p *projectConnections) beginClose() {
	p.mu.Lock()
	p.closed = true
	apis, sessions := make([]*LocalAPI, 0, len(p.apis)), make([]*developmentSession, 0, len(p.sessions))
	for _, h := range p.apis {
		apis = append(apis, h)
	}
	for _, session := range p.sessions {
		sessions = append(sessions, session)
	}
	p.mu.Unlock()
	for _, session := range sessions {
		session.cancel()
	}
	for _, h := range apis {
		h.BeginClose()
	}
}

func (p *projectConnections) wait() {
	p.mu.Lock()
	sessions := make([]*developmentSession, 0, len(p.sessions))
	for _, session := range p.sessions {
		sessions = append(sessions, session)
	}
	p.mu.Unlock()
	for _, session := range sessions {
		<-session.done
	}
}
