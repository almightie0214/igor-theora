package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func canonicalProjectFolder(ctx context.Context, path string) (string, string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, '\x00') {
		return "", "", errProjectFolder
	}
	path, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", "", errProjectFolder
	}
	identity, err := studio.ObserveSourceRepositoryIdentity(ctx, path)
	if err != nil {
		return "", "", errProjectFolder
	}
	return path, identity, nil
}

func (p *projectConnections) open(ctx context.Context, path string, project flow.ProjectKey) (projectConnection, error) {
	p.setupMu.Lock()
	defer p.setupMu.Unlock()
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return projectConnection{}, studio.ErrUnavailable
	}
	if project != "" {
		record, err := p.lookup(ctx, "", project)
		if err != nil {
			return record, err
		}
		path = record.Path
	}
	path, identity, err := canonicalProjectFolder(ctx, path)
	if err != nil {
		return projectConnection{}, err
	}
	record, err := p.lookup(ctx, path, "")
	if errors.Is(err, sql.ErrNoRows) {
		record, err = p.prepare(ctx, path, identity)
	}
	if err != nil {
		return record, err
	}
	if record.SourceIdentity != identity {
		return record, errProjectFolder
	}
	if err = p.persist(ctx, record); err != nil {
		return record, err
	}
	if err = p.attach(ctx, record); err != nil {
		return record, err
	}
	return record, nil
}

func (p *projectConnections) prepare(ctx context.Context, path, identity string) (projectConnection, error) {
	project := flow.ProjectKey(fmt.Sprintf("project-%x", sha256.Sum256([]byte(identity))))
	record := projectConnection{Project: project, Name: filepath.Base(path), Path: path, SourceIdentity: identity}
	if p.defaults.Development == nil {
		return record, errProjectFolder
	}
	branch, err := nativeprocess.CommandContext(ctx, "git", "-C", path, "symbolic-ref", "--quiet", "HEAD").Output()
	if err != nil {
		return record, errProjectFolder
	}
	if err = nativeprocess.CommandContext(ctx, "git", "-C", path, "rev-parse", "--verify", "HEAD^{commit}").Run(); err != nil {
		return record, errProjectFolder
	}
	root := filepath.Join(path, ".theora")
	if err = validateProjectFolderRoots(root); err != nil {
		return record, err
	}
	if err = os.MkdirAll(filepath.Join(root, "data"), 0700); err != nil {
		return record, err
	}
	reservedTarget := filepath.Join(root, "data", "integration.git")
	// Only a new dedicated target is initialized. Existing material is never
	// re-pinned, reset, replaced, or treated as a successful past publication.
	if _, err = os.Lstat(reservedTarget); !errors.Is(err, os.ErrNotExist) {
		return record, errProjectFolder
	}
	// A failed/cancelled clone retains its owned directory but cannot block a
	// later attempt. Only a completed target is pinned in the connection record.
	targetPath, err := os.MkdirTemp(filepath.Join(root, "data"), "integration-")
	if err != nil {
		return record, err
	}
	if err = nativeprocess.CommandContext(ctx, "git", "clone", "--bare", "--no-hardlinks", "--", path, targetPath).Run(); err != nil {
		return record, errProjectFolder
	}
	target, err := studio.PinIntegrationGitTarget(ctx, string(project)+"/"+strings.TrimSpace(string(branch)), targetPath, strings.TrimSpace(string(branch)))
	if err != nil {
		return record, err
	}
	d := *p.defaults.Development
	d.GitRepository, d.WorktreeRoot, d.ScratchRoot = path, filepath.Join(root, "worktrees"), filepath.Join(root, "scratch")
	d.IntegrationGitTarget = target
	record.Development = &d
	return record, validateProjectDevelopment(&d)
}

// Reject predictable path conflicts before creating an integration repository.
// A failed preflight leaves no target that could be mistaken for prior work.
func validateProjectFolderRoots(root string) error {
	for _, name := range []string{"data", "worktrees", "scratch"} {
		if err := validateProjectDirectoryAncestor(filepath.Join(root, name)); err != nil {
			return err
		}
	}
	return nil
}

func (p *projectConnections) attach(ctx context.Context, record projectConnection) error {
	if err := validateProjectDevelopment(record.Development); err != nil {
		return err
	}
	p.mu.Lock()
	attached, closed := p.apis[record.Project] != nil, p.closed
	p.mu.Unlock()
	if closed {
		return studio.ErrUnavailable
	}
	if attached {
		return nil
	}
	c := p.defaults
	c.Project, c.Development = record.Project, record.Development
	sessionConfig := DevelopmentSessionConfig{API: c}
	if err := configureDevelopmentRuntime(ctx, p.server.runtime, sessionConfig); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return studio.ErrUnavailable
	}
	h := p.server.runtime.projectAPI(c, p.server.handler.session)
	execution, cancel := context.WithCancel(p.ctx)
	session := &developmentSession{rt: p.server.runtime, config: sessionConfig, gates: make(map[string]*sessionGate), done: make(chan struct{}), cancel: cancel}
	h.changed = session.signal.wake
	h.developmentRoutes(session)
	p.server.runtime.agents.setMaestroQuery(record.Project, c.MaestroQuery)
	p.apis[record.Project], p.sessions[record.Project] = h, session
	go session.run(execution)
	return nil
}
