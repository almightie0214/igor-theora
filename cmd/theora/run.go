package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type clock struct{}

func (clock) Now() time.Time { return time.Now() }
func (clock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}
func (clock) Wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func authenticate(ctx context.Context, command, project string, out io.Writer) error {
	path := filepath.Join(project, ".theora", "config", "codex-auth.json")
	if command == "logout" {
		return codex.Logout(path)
	}
	_, err := codex.Login(ctx, codex.LoginOptions{Path: path, Out: out})
	return err
}

func runEngine(ctx context.Context, cfg config.Config, logger *slog.Logger) (err error) {
	path := filepath.Join(cfg.Project.Path, ".theora", "data", "run.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := acquireLock(path)
	if err != nil {
		return fmt.Errorf("acquire run lock (another instance may be running): %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(path)) }()
	_, writeErr := fmt.Fprintln(lock, os.Getpid())
	if err := errors.Join(writeErr, lock.Close()); err != nil {
		return err
	}
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	repo, err := gitops.Open(ctx, cfg.Project.Path, cfg.Project.Branch)
	if err != nil {
		return err
	}
	provider := &fileProvider{path: filepath.Join(cfg.Project.Path, ".theora", "config", "codex-auth.json"), logger: logger}
	if _, err := provider.client(); err != nil {
		return fmt.Errorf("load authentication; run theora login: %w", err)
	}
	e := engine.New(engine.Deps{
		Store: s, Git: repo, Provider: provider, Clock: clock{}, Logger: logger,
		Limits: engineLimits(cfg), GateCommands: cfg.Gate.Commands, RunAllow: cfg.Tools.RunAllow,
		Roles:       engine.Roles{Implementer: engine.Role{Provider: cfg.Roles.Implementer.Provider, Model: cfg.Roles.Implementer.Model, Effort: cfg.Roles.Implementer.Effort}, Reviewer: engine.Role{Provider: cfg.Roles.Reviewer.Provider, Model: cfg.Roles.Reviewer.Model, Effort: cfg.Roles.Reviewer.Effort}},
		ProjectPath: cfg.Project.Path, Branch: cfg.Project.Branch, RoleContractsDir: cfg.Project.RoleContracts,
	})
	if err := e.Reset(ctx); err != nil {
		return err
	}
	return e.Run(ctx)
}

// acquireLock replaces a lock whose recorded pid no longer runs, once. A
// live pid or an unreadable pid keeps the existing refusal.
// Known ceiling: two instances finding the same stale lock race between
// read, remove, and create, so both may acquire. Closing that needs
// flock/LockFileEx, which is out of Phase 1 scope.
func acquireLock(path string) (*os.File, error) {
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if !errors.Is(err, fs.ErrExist) {
		return lock, err
	}
	data, readErr := os.ReadFile(path)
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
	if readErr != nil || convErr != nil || pid <= 0 || processAlive(pid) {
		return nil, err
	}
	if err := os.Remove(path); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}

func engineLimits(c config.Config) engine.Limits {
	l := c.Limits
	return engine.Limits{
		MaxParallelTasks: l.MaxParallelTasks, MaxAttempts: l.MaxAttempts, MaxFixRounds: l.MaxFixRounds,
		MaxTotalTokens: l.MaxTotalTokens, MaxInputChars: l.MaxInputChars, NoProgressWindow: l.NoProgressWindow,
		MaxRunDuration: time.Duration(l.MaxRunDuration), RunTimeout: time.Duration(c.Tools.RunTimeout), GateTimeout: time.Duration(c.Gate.Timeout),
		TickInterval: time.Duration(l.TickInterval), DirtyPollInterval: time.Duration(l.DirtyPollInterval), DirtyWaitLimit: time.Duration(l.DirtyWaitLimit),
		ProviderBackoffInitial: time.Duration(l.ProviderBackoffInitial), ProviderBackoffMax: time.Duration(l.ProviderBackoffMax),
	}
}

// Reload credentials after an operator logs in while admission is paused.
type fileProvider struct {
	mu      sync.Mutex
	path    string
	stamp   time.Time
	current *codex.Client
	logger  *slog.Logger
}

func (p *fileProvider) client() (*codex.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	info, err := os.Stat(p.path)
	if err != nil {
		return nil, codex.ErrNotLoggedIn
	}
	if p.current == nil || !info.ModTime().Equal(p.stamp) {
		auth, err := codex.LoadAuth(p.path)
		if err != nil {
			return nil, err
		}
		p.current, p.stamp = codex.NewClient(auth, codex.Options{Logger: p.logger}), info.ModTime()
	}
	return p.current, nil
}

func (p *fileProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	client, err := p.client()
	if err != nil {
		return codex.Response{}, &codex.ErrProviderRejected{Body: "authentication changed; run theora login"}
	}
	return client.Complete(ctx, req)
}
