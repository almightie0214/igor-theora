package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

var errRunGateInvalid = errors.New("theora.gate.json을 정의하라 (theora init이 초안을 쓴다)")
var errRunContextInvalid = errors.New("role context_tokens configuration error")

func runConfigurationError(err error) bool {
	return errors.Is(err, errRunGateInvalid) || errors.Is(err, errRunContextInvalid)
}

func startRun(ctx context.Context, cfg config.Config, a arguments, out, stderr io.Writer, logger *slog.Logger, checkGh func(context.Context, string) error) (int, error) {
	if a.child {
		if err := requireRunRelease(ctx, cfg, checkGh); err != nil {
			return 2, err
		}
	}
	return runCommand(ctx, cfg, a, out, stderr, logger)
}

// Only the child checks release prerequisites, after config load and before
// starting the engine. Other commands and the supervising parent do not.
func requireRunRelease(ctx context.Context, cfg config.Config, checkGh func(context.Context, string) error) error {
	if cfg.Project.ReleaseBranch == "" {
		return nil
	}
	repo, err := gitops.Open(ctx, cfg.Project.Path, cfg.Project.Branch)
	if err != nil {
		return err
	}
	_, exists, err := repo.Upstream(ctx, cfg.Project.Branch)
	if err != nil || !exists {
		return errors.New("release에는 upstream이 필요하다: git push -u <remote> <branch>")
	}
	if err := checkGh(ctx, cfg.Project.Path); err != nil {
		return fmt.Errorf("release에는 gh 인증이 필요하다: gh auth login: %w", err)
	}
	return nil
}

func ghAuthStatus(ctx context.Context, project string) error {
	cmd := exec.CommandContext(ctx, "gh", "auth", "status")
	cmd.Dir = project
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	return cmd.Run()
}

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

func authenticate(ctx context.Context, command, provider, account, project string, out io.Writer) error {
	if command == "logout" {
		return logoutAccount(project, provider, account)
	}
	return addAccount(ctx, provider, project, func(ctx context.Context, path string) error {
		return loginProvider(ctx, provider, path, out, codex.LoginOptions{}, codex.DeviceOptions{})
	})
}

// loginProvider is shared by the CLI and console; endpoints and polling time
// are injectable without changing project configuration.
func loginProvider(ctx context.Context, provider, path string, out io.Writer, pkce codex.LoginOptions, device codex.DeviceOptions) error {
	if provider == "xai" {
		device.Path = path
		device.Show = func(url, code string) error {
			_, err := fmt.Fprintf(out, "%s\n%s\n", url, code)
			return err
		}
		_, err := codex.LoginDevice(ctx, device)
		return err
	}
	pkce.Config = codex.CodexLoginConfig()
	if provider == "claude" {
		pkce.Config = codex.ClaudeLoginConfig()
	}
	pkce.Path, pkce.Out = path, out
	_, err := codex.Login(ctx, pkce)
	return err
}

func runEngine(ctx context.Context, cfg config.Config, logger *slog.Logger, addresses ...string) (err error) {
	port, err := openWakePort(wakeTarget(addresses))
	if err != nil {
		return err
	}
	// Start accepting only after the engine exists. Early setup failures close
	// the listener directly because no serving goroutine has been started.
	defer port.listener.Close()
	path := filepath.Join(cfg.Project.Path, ".theora", "data", "run.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := acquireLock(path)
	if err != nil {
		return fmt.Errorf("acquire run lock (another instance may be running): %w", err)
	}
	defer func() {
		if removeErr := os.Remove(path); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove run lock: %w", removeErr))
		}
	}()
	_, writeErr := fmt.Fprintln(lock, os.Getpid())
	if err := errors.Join(writeErr, lock.Close()); err != nil {
		return err
	}
	deps, closeDeps, err := runDeps(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := closeDeps(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close run store: %w", closeErr))
		}
	}()
	provider := deps.Provider.(*fileProvider)
	provider.wake = port.listener.Addr().String()
	return serveChild(ctx, cfg.Project.Path, deps, port, provider.quota)
}

func runDeps(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return engine.Deps{}, nil, err
	}
	deps, err := assembleRunDeps(ctx, cfg, logger, s)
	if err != nil {
		return engine.Deps{}, nil, errors.Join(err, s.Close())
	}
	return deps, s.Close, nil
}

func assembleRunDeps(ctx context.Context, cfg config.Config, logger *slog.Logger, s *store.Store) (engine.Deps, error) {
	repo, err := gitops.Open(ctx, cfg.Project.Path, cfg.Project.Branch)
	if err != nil {
		return engine.Deps{}, err
	}
	if err := requireRunGate(ctx, repo); err != nil {
		return engine.Deps{}, err
	}
	provider := newFileProvider(cfg.Project.Path, logger)
	provider.store = s
	for _, name := range []string{cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider} {
		if _, err := provider.client(ctx, name); err != nil {
			return engine.Deps{}, err
		}
	}
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	roles, err := runRoles(ctx, cfg.Roles, func() (*codex.Client, error) { return provider.client(ctx, "codex") }, logger)
	if err != nil {
		return engine.Deps{}, err
	}
	state, err := readRunState(cfg.Project.Path)
	if err != nil {
		return engine.Deps{}, err
	}
	var hosting engine.Hosting
	if cfg.Project.ReleaseBranch != "" {
		hosting = gitops.GitHub{ProjectPath: cfg.Project.Path}
	}
	return engine.Deps{
		Hosting: hosting, ReleaseBranch: cfg.Project.ReleaseBranch,
		Store: s, Git: repo, Provider: provider, Clock: clock{}, Logger: logger,
		Limits: engineLimits(cfg), RunAllow: cfg.Tools.RunAllow,
		Roles: roles, ParentState: state["parent"],
		ProjectPath: cfg.Project.Path, Branch: cfg.Project.Branch, RoleContractsDir: cfg.Project.RoleContracts,
	}, nil
}

func runRoles(ctx context.Context, roles config.Roles, client func() (*codex.Client, error), logger *slog.Logger) (engine.Roles, error) {
	var catalog map[string]int
	if roles.Implementer.Provider == "codex" || roles.Reviewer.Provider == "codex" || roles.Maestro.Provider == "codex" || roles.Briefer.Provider == "codex" {
		c, err := client()
		if err == nil {
			catalog, err = c.Catalog(ctx)
		}
		if ctx.Err() != nil {
			return engine.Roles{}, ctx.Err()
		}
		if err != nil {
			logger.Info("codex catalog unavailable; falling back to context table", "error", err)
		}
	}
	var result engine.Roles
	for _, entry := range []struct {
		name string
		role config.Role
		dest *engine.Role
	}{{"implementer", roles.Implementer, &result.Implementer}, {"reviewer", roles.Reviewer, &result.Reviewer}, {"maestro", roles.Maestro, &result.Maestro}, {"briefer", roles.Briefer, &result.Briefer}} {
		tokens, source, err := config.ResolveContextTokens(entry.name, entry.role, catalog)
		if err != nil {
			return engine.Roles{}, fmt.Errorf("%w: %v", errRunContextInvalid, err)
		}
		*entry.dest = engine.Role{Provider: entry.role.Provider, Model: entry.role.Model, Effort: entry.role.Effort, ServiceTier: entry.role.ServiceTier, ContextTokens: tokens}
		logger.Info("role context window", "role", entry.name, "model", entry.role.Model, "context_tokens", tokens, "source", source, "service_tier", entry.role.ServiceTier)
	}
	return result, nil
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

func requireRunGate(ctx context.Context, repo *gitops.Repo) error {
	head, err := repo.Head(ctx)
	if err != nil {
		return err
	}
	data, err := repo.FileAt(ctx, head, "theora.gate.json")
	if err == nil {
		_, err = config.ParseGate(data)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("%w: %v", errRunGateInvalid, err)
	}
	return nil
}

func engineLimits(c config.Config) engine.Limits {
	l := c.Limits
	return engine.Limits{
		MaxParallelTasks: l.MaxParallelTasks, MaxAttempts: l.MaxAttempts, MaxFixRounds: l.MaxFixRounds,
		MaxTotalTokens: l.MaxTotalTokens, NoProgressWindow: l.NoProgressWindow,
		MaxRunDuration: time.Duration(l.MaxRunDuration), RunTimeout: time.Duration(c.Tools.RunTimeout),
		TickInterval:           time.Duration(l.TickInterval),
		ProviderBackoffInitial: time.Duration(l.ProviderBackoffInitial), ProviderBackoffMax: time.Duration(l.ProviderBackoffMax),
	}
}

// Reload only the selected provider's credentials after an operator logs in.
type fileProvider struct {
	mu        sync.Mutex
	files     map[string]*providerFile
	dir       string
	order     accountOrderCache
	state     accountsState
	statePath string
	logger    *slog.Logger
	store     *store.Store
	wake      string
	now       func() time.Time
	latest    func(context.Context, string) (string, error)
}

type providerFile struct {
	mu      sync.Mutex
	path    string
	stamp   time.Time
	current *codex.Client
	auth    *codex.Auth
	checked time.Time
}

func newFileProvider(project string, logger *slog.Logger) *fileProvider {
	return newFileProviderAt(project, logger, time.Now)
}

func newFileProviderAt(project string, logger *slog.Logger, now func() time.Time) *fileProvider {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	p := &fileProvider{files: make(map[string]*providerFile), dir: filepath.Join(project, ".theora", "config"), logger: logger, wake: wakeAddress, now: now,
		statePath: filepath.Join(project, ".theora", "data", "accounts.state"),
		latest:    func(ctx context.Context, name string) (string, error) { return codex.LatestCLIVersion(ctx, name) }}
	for _, name := range []string{"codex", "claude", "xai"} {
		p.files[name] = &providerFile{path: filepath.Join(project, ".theora", "config", name+"-auth.json")}
	}
	p.resetAccountState()
	return p
}

func (p *fileProvider) client(ctx context.Context, name string) (*codex.Client, error) {
	client, _, err := p.selectedClient(ctx, name)
	return client, err
}

func (p *fileProvider) selectedClient(ctx context.Context, name string) (*codex.Client, string, error) {
	if name == "" {
		name = "codex"
	}
	p.mu.Lock()
	keys := readAccountOrderIfChanged(p.dir, name, &p.order, p.logger)
	key := name
	if len(keys) != 0 {
		key = keys[0]
	}
	file := p.files[key]
	if file == nil && len(keys) != 0 {
		_, number, _ := accountNumberFromKey(name, key)
		file = &providerFile{path: filepath.Join(p.dir, accountFileName(name, number, ".json"))}
		p.files[key] = file
	}
	p.mu.Unlock()
	if file == nil {
		return nil, key, &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", name, name)}
	}
	client, err := p.loadClient(name, file)
	if err == nil {
		p.updateUserAgent(ctx, name, file)
	}
	return client, key, err
}

// The account mutex serializes initialization and Reload, which can wait for
// an in-flight refresh. It never holds up another account's selection.
func (p *fileProvider) loadClient(name string, file *providerFile) (*codex.Client, error) {
	file.mu.Lock()
	defer file.mu.Unlock()
	missing := &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", name, name)}
	info, err := os.Stat(file.path)
	if errors.Is(err, os.ErrNotExist) {
		file.stamp = time.Time{}
		return nil, missing
	}
	if err != nil {
		return nil, &codex.ErrProviderRejected{Body: "cannot read " + name + " authentication"}
	}
	if file.current != nil && !info.ModTime().Equal(file.stamp) {
		if err := file.auth.Reload(); err != nil {
			return nil, &codex.ErrProviderRejected{Body: "invalid " + name + " authentication; run theora login --provider " + name, Cause: err}
		}
		file.stamp = info.ModTime()
	}
	if file.current == nil {
		auth, err := codex.LoadAuth(file.path)
		if errors.Is(err, codex.ErrNotLoggedIn) {
			return nil, missing
		}
		if err != nil || auth.Provider != name {
			return nil, &codex.ErrProviderRejected{Body: "invalid " + name + " authentication; run theora login --provider " + name}
		}
		opts := codex.CodexOptions(auth)
		switch name {
		case "xai":
			opts = codex.XAIOptions()
		case "claude":
			opts = claude.Options(auth)
		}
		opts.Logger = p.logger
		file.auth = auth
		file.current, file.stamp = codex.NewClient(auth, opts), info.ModTime()
	}
	return file.current, nil
}

func (p *fileProvider) updateUserAgent(ctx context.Context, name string, file *providerFile) {
	if codex.CLIUserAgent(name, "") == "" {
		return
	}
	now := p.now()
	file.mu.Lock()
	if !file.checked.IsZero() && now.Sub(file.checked) < 24*time.Hour {
		file.mu.Unlock()
		return
	}
	file.checked = now
	auth := file.auth
	file.mu.Unlock()
	version, err := p.latest(ctx, name)
	if err == nil {
		err = auth.SetUserAgent(codex.CLIUserAgent(name, version))
	}
	if err != nil {
		p.logger.Info("CLI version check failed", "provider", name)
	}
}

func (p *fileProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	if req.Provider == "" {
		req.Provider = "codex"
	}
	client, key, err := p.selectedClient(ctx, req.Provider)
	if err != nil {
		return codex.Response{}, err
	}
	req = p.accountRequest(key, req)
	result, err := client.Complete(ctx, req)
	if err == nil && result.Status != "failed" {
		p.markAccountActive(req.Provider, key)
	}
	if result.Quota != nil && p.store != nil {
		p.saveQuota(ctx, req.Provider, *result.Quota)
	}
	return result, err
}

func (p *fileProvider) saveQuota(ctx context.Context, provider string, q codex.Quota) {
	value := store.Quota{Plan: q.Plan, Credits: q.Credits}
	for _, w := range q.Windows {
		value.Windows = append(value.Windows, store.QuotaWindow{Label: w.Label, UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, Severity: w.Severity})
	}
	changed, err := p.store.MergeQuota(ctx, provider, value, time.Now())
	if err != nil {
		p.logger.Warn("save provider quota", "provider", provider, "error", err)
		return
	}
	if !changed {
		return
	}
	conn, err := net.DialTimeout("tcp", p.wake, time.Second)
	if err != nil {
		p.logger.Warn("wake after provider quota", "provider", provider, "error", err)
		return
	}
	_ = conn.Close()
}
