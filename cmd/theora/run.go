package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type runConfigurationFault string

func (e runConfigurationFault) Error() string {
	return lang.Text(lang.Current(), string(e))
}

const errRunGateInvalid runConfigurationFault = "theora.gate.json을 정의하라 (theora init이 초안을 쓴다)"
const errRunContextInvalid runConfigurationFault = "role context_tokens configuration error"
const errRunHarnessMissing runConfigurationFault = "project.harness_contract를 적어라"
const errRunHarnessUnreadable runConfigurationFault = "project.harness_contract 파일을 읽을 수 없다"

func runConfigurationError(err error) bool {
	return errors.Is(err, errRunGateInvalid) || errors.Is(err, errRunContextInvalid) || errors.Is(err, errRunHarnessMissing) || errors.Is(err, errRunHarnessUnreadable) || errors.Is(err, gitops.ErrSymbolicTheoraRef)
}

func startRun(ctx context.Context, cfg config.Config, a arguments, out, stderr io.Writer, logger *slog.Logger, checkGh func(context.Context, string) error) (int, error) {
	if a.child {
		if err := checkChildExecution(ctx, cfg.Project.Path); err != nil {
			return runChild(ctx, cfg.Project.Path, err)
		}
		if a.coldStart != 0 {
			parent, err := readParentState(cfg.Project.Path)
			if err != nil {
				return 1, err
			}
			if parent.PID != a.coldStart || parent.ColdStart != a.coldStart {
				return 1, errors.New(lang.Text(lang.Current(), "냉기동 부모 pid가 일치하지 않습니다"))
			}
			if code, err := coldChildControl(ctx, cfg.Project.Path, a, parentOptions{}); err != nil {
				return code, err
			}
		}
		build := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
			deps, close, err := checkedRunDeps(ctx, cfg, logger, checkGh)
			deps.BinaryPath = a.binary
			return deps, close, err
		}
		return runChild(ctx, cfg.Project.Path, runEngine(ctx, cfg, logger, build, a.wakeAt))
	}
	return runCommand(ctx, cfg, a, out, stderr, logger)
}

func runHosting(ctx context.Context, repo runRepository, cfg config.Config, logger *slog.Logger, checkGh func(context.Context, string) error) (engine.Hosting, error) {
	remote, enabled, err := hostingEnabled(ctx, repo, cfg, checkGh)
	if err != nil {
		return nil, err
	}
	var hosting engine.Hosting
	mode := "off"
	if enabled {
		hosting = gitops.GitHub{ProjectPath: cfg.Project.Path}
		mode = "on"
	}
	if remote == "" {
		remote = "none"
		if _, err := repo.RefHead(ctx, "refs/theora/"+cfg.Project.Branch); err != nil {
			return nil, err
		}
	}
	logger.Info("upstream: " + remote + "; hosting: " + mode)
	return hosting, nil
}

// Registration and run startup use the same hosting decision.
func hostingEnabled(ctx context.Context, repo hostingRepository, cfg config.Config, checkGh func(context.Context, string) error) (string, bool, error) {
	remote, exists, err := repo.Upstream(ctx, cfg.Project.Branch)
	if err != nil {
		return "", false, err
	}
	if !exists {
		return "", false, nil
	}
	return remote, checkGh(ctx, cfg.Project.Path) == nil, nil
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

func authenticate(ctx context.Context, command, provider, account, project string, out io.Writer, logins ...func(context.Context, string) error) error {
	if _, err := config.SettingsDir(); err != nil {
		return err
	}
	if command == "logout" {
		if err := logoutAccount(project, provider, account); err != nil {
			return err
		}
		wakeAccountProjects(project)
		return nil
	}
	login := func(ctx context.Context, path string) error {
		return loginProvider(ctx, provider, path, out, codex.LoginOptions{}, codex.DeviceOptions{})
	}
	if len(logins) > 0 {
		login = logins[0]
	}
	if err := addAccount(ctx, provider, project, login); err != nil {
		return err
	}
	wakeAccountProjects(project)
	return nil
}

func wakeAccountProjects(project string) {
	connectProjectWake(project, "")
	registry, err := projectRegistryRead()
	if err != nil {
		slog.Warn("read projects after authentication", "error", err)
		return
	}
	for _, entry := range registry.Projects {
		if !sameProjectPath(entry.Path, project) {
			connectProjectWake(entry.Path, "")
		}
	}
}

// Endpoints and polling time are injectable without changing project configuration.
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

func runEngine(ctx context.Context, cfg config.Config, logger *slog.Logger, buildDeps func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error), addresses ...string) (err error) {
	port, publish, err := openExecutionPort(ctx, cfg.Project.Path, addresses)
	if err != nil {
		return err
	}
	// Accept only after the engine exists; a setup failure closes the listener because no serve goroutine has started.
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
	deps, closeDeps, err := buildDeps(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := closeDeps(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close run store: %w", closeErr))
		}
	}()
	if publish {
		remove, err := publishExecutionEndpoint(cfg.Project.Path, port)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, remove()) }()
	}
	provider := deps.Provider.(*fileProvider)
	if !publish {
		provider.wake = port.listener.Addr().String()
	}
	return serveChild(ctx, cfg.Project.Path, deps, port, provider.quota)
}

func checkedRunDeps(ctx context.Context, cfg config.Config, logger *slog.Logger, checkGh func(context.Context, string) error) (engine.Deps, func() error, error) {
	judge := runJudge(cfg)
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return engine.Deps{}, nil, err
	}
	deps, err := assembleRunDeps(ctx, cfg, logger, s, func() *fileProvider { return newFileProvider(cfg.Project.Path, logger) }, judge, checkGh)
	if err != nil {
		return engine.Deps{}, nil, errors.Join(err, s.Close())
	}
	return deps, s.Close, nil
}

func assembleRunDeps(ctx context.Context, cfg config.Config, logger *slog.Logger, s *store.Store, newProvider func() *fileProvider, judge engine.Judge, checks ...func(context.Context, string) error) (engine.Deps, error) {
	deps, err := assembleProjectDeps(ctx, cfg, logger, s, func() *fileProvider {
		provider := newProvider()
		provider.setKeepAlive(cfg.Cache.KeepAlive)
		provider.useStore(ctx, s)
		return provider
	}, judge, checks...)
	if err != nil {
		return engine.Deps{}, err
	}
	state, err := readRunState(cfg.Project.Path)
	if err != nil {
		return engine.Deps{}, err
	}
	provider := deps.Provider.(*fileProvider)
	deps.Reload = newSettingsReader(cfg, deps.Logger, provider.client).withKeepAlive(provider.setKeepAlive).reload
	deps.ColdDone, err = childColdDone(state)
	if err != nil {
		return engine.Deps{}, err
	}
	if err := childStartupGoal(ctx, cfg.Project.Path, engine.BinaryRevision(), deps.Git); err != nil {
		deps.Logger.Warn("register replacement startup Goal", "error", err)
	}
	if err := attachLineBudget(ctx, &deps); err != nil {
		return engine.Deps{}, err
	}
	return deps, nil
}

func assembleProjectDeps(ctx context.Context, cfg config.Config, logger *slog.Logger, s *store.Store, newProvider func() *fileProvider, judge engine.Judge, checks ...func(context.Context, string) error) (engine.Deps, error) {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	if err := logContractSources(cfg.Project, logger); err != nil {
		return engine.Deps{}, err
	}
	repo, err := gitops.Open(ctx, cfg.Project.Path, cfg.Project.Branch)
	if err != nil {
		return engine.Deps{}, err
	}
	checkGh := ghAuthStatus
	if len(checks) > 0 {
		checkGh = checks[0]
	}
	hosting, err := runHosting(ctx, repo, cfg, logger, checkGh)
	if err != nil {
		return engine.Deps{}, err
	}
	if err := requireRunGate(ctx, repo, logger); err != nil {
		return engine.Deps{}, err
	}
	provider := newProvider()
	if err := checkRoleClients(ctx, cfg.Roles, provider); err != nil {
		return engine.Deps{}, err
	}
	roles, err := runRoles(ctx, cfg.Roles, cfg.Models, liveRoleWindows(ctx, func(name string) (*codex.Client, error) { return provider.client(ctx, name) }), logger)
	if err != nil {
		return engine.Deps{}, err
	}
	deps := engine.Deps{
		StateChanged: func() { sendChange(cfg.Project.Path, []string{"run.state"}) },
		Judge:        judge, JudgeSettings: judgeSettings(cfg.Judge), Hosting: hosting,
		Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{}, Logger: logger,
		MeasureDuplicates: measureDuplicates,
		Limits:            engineLimits(cfg), RunAllow: cfg.Tools.RunAllow,
		Roles: roles, Retro: cfg.Retro,
		KeepAlive:   provider.keepAlive,
		ProjectPath: cfg.Project.Path, Branch: cfg.Project.Branch, RoleContractsDir: cfg.Project.RoleContracts, HarnessContract: cfg.Project.HarnessContract,
	}
	attachGoalRegistration(&deps, &goalIssues{host: hosting, wait: clock{}.Wait})
	return deps, nil
}

func logContractSources(project config.Project, logger *slog.Logger) error {
	sources, err := engine.ContractSources(project.Path, project.RoleContracts, project.HarnessContract)
	if err != nil {
		return err
	}
	file := project.HarnessContract
	if sources["harness"] == "project" {
		file = filepath.Join(project.Path, ".theora", "AGENTS.md")
	} else if err := openHarnessFile(file); err != nil {
		return err
	}
	attrs := []any{"harness_file", file}
	for _, name := range []string{"harness", "implementer", "reviewer", "maestro", "briefer", "designer", "curator", "retro"} {
		attrs = append(attrs, name, sources[name])
	}
	logger.Info("contracts", attrs...)
	return nil
}

// Stat before open: opening a FIFO would wait for a writer.
func openHarnessFile(path string) error {
	if path == "" {
		return errRunHarnessMissing
	}
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("not a regular file")
	}
	if err == nil {
		var file *os.File
		if file, err = os.Open(path); err == nil {
			err = file.Close()
		}
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %v", errRunHarnessUnreadable, path, err)
	}
	return nil
}

func attachGoalRegistration(deps *engine.Deps, issues *goalIssues) {
	deps.RegisterGoal = func(ctx context.Context, card []byte) (string, error) {
		return syncGoalIssue(ctx, deps.ProjectPath, issues, deps.Store, card)
	}
}

func runRoles(ctx context.Context, roles config.Roles, models config.Models, live func(string) (map[string]int, error), logger *slog.Logger) (engine.Roles, error) {
	catalog, err := runRoleCatalog(ctx, roles, models, live, logger)
	if err != nil {
		return engine.Roles{}, err
	}
	var result engine.Roles
	for _, entry := range []struct {
		name string
		role config.Role
		dest *engine.Role
	}{{"implementer", roles.Implementer, &result.Implementer}, {"reviewer", roles.Reviewer, &result.Reviewer}, {"maestro", roles.Maestro, &result.Maestro}, {"briefer", roles.Briefer, &result.Briefer}, {"curator", roles.Curator, &result.Curator}, {"retro", roles.Retro, &result.Retro}} {
		if (entry.name == "curator" || entry.name == "retro") && entry.role.Provider == "" {
			continue
		}
		resolved, err := resolveRoleList(entry.name, entry.role, catalog, true, logger)
		if err != nil {
			return engine.Roles{}, err
		}
		*entry.dest = resolved
	}
	return result, nil
}

// Replaces a lock whose recorded pid is not running, once. A live or unreadable pid keeps the refusal.
// Two instances can both acquire the same stale lock; closing that needs an OS file lock.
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

func requireRunGate(ctx context.Context, repo gateRepository, logger *slog.Logger) error {
	head, err := repo.Head(ctx)
	if err != nil {
		return err
	}
	data, err := repo.FileAt(ctx, head, "theora.gate.json")
	if errors.Is(err, gitops.ErrFileNotFound) {
		if logger == nil {
			logger = slog.Default()
		}
		logger.Info("gate: none")
		return warnAbsentGate(ctx, repo, head, logger)
	}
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

func warnAbsentGate(ctx context.Context, repo gateRepository, head string, logger *slog.Logger) error {
	for _, marker := range []string{"go.mod", "Cargo.toml", "package.json", "pyproject.toml"} {
		data, err := repo.FileAt(ctx, head, marker)
		if errors.Is(err, gitops.ErrFileNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if marker == "package.json" {
			var pkg struct{ Scripts map[string]json.RawMessage }
			if json.Unmarshal(data, &pkg) != nil {
				continue
			}
			if _, exists := pkg.Scripts["test"]; !exists {
				continue
			}
		}
		logger.Warn(fmt.Sprintf(lang.Text(lang.Current(), "gate 없음: %s가 있다. theora.gate.json을 두라"), marker))
		break
	}
	return nil
}

func engineLimits(c config.Config) engine.Limits {
	l := c.Limits
	return engine.Limits{
		SharedPaths:      l.SharedPaths,
		MaxParallelTasks: l.MaxParallelTasks, MaxAttempts: l.MaxAttempts, MaxFixRounds: l.MaxFixRounds,
		MaxTotalTokens: l.MaxTotalTokens, NoProgressWindow: l.NoProgressWindow, CompactionPercent: l.CompactionPercent,
		MaxRunDuration: time.Duration(l.MaxRunDuration), RunTimeout: time.Duration(c.Tools.RunTimeout),
		ProviderBackoffInitial: time.Duration(l.ProviderBackoffInitial), ProviderBackoffMax: time.Duration(l.ProviderBackoffMax),
	}
}

type fileProvider struct {
	mu              sync.Mutex
	files           map[string]*providerFile
	dir             string
	project         string
	order           accountOrderCache
	state           accountsState
	statePath       string
	logger          *slog.Logger
	store           *store.Store
	wake            string
	now             func() time.Time
	latest          func(context.Context, string) (string, error)
	keepAliveValues map[string]bool
	portalBase      string // empty reads codex.HivePortalBase; a test owns its own value
	quotas          map[string]codex.Quota
	credits         creditsCache
	skipping        map[string]codex.QuotaWindow
	queried         map[string]time.Time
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
	return newFileProviderState(project, filepath.Join(project, ".theora", "data", "accounts.state"), logger, now)
}

func newFileProviderState(project, statePath string, logger *slog.Logger, now func() time.Time) *fileProvider {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	p := &fileProvider{files: make(map[string]*providerFile), dir: settingsDir(), project: project, logger: logger, now: now,
		statePath: statePath,
		latest:    func(ctx context.Context, name string) (string, error) { return codex.LatestCLIVersion(ctx, name) },
		quotas:    make(map[string]codex.Quota), skipping: make(map[string]codex.QuotaWindow), queried: make(map[string]time.Time)}
	for _, provider := range codex.Providers {
		p.files[provider.ID] = &providerFile{path: authPath(provider.ID)}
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
	file, key, blocked := p.nextAccount(name, "", nil)
	if file == nil {
		if blocked.usage {
			return nil, name, &codex.ErrAccountExhausted{Until: blocked.until}
		}
		return nil, name, &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", name, name)}
	}
	client, err := p.loadClient(name, file)
	if err == nil {
		p.updateUserAgent(ctx, name, file)
	}
	return client, key, err
}

// Serializes initialization and Reload, which can wait for a refresh, without holding up another account's selection.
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
		opts := providerOptions(name, auth)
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
	if file.auth.IsAPIKey() || !file.checked.IsZero() && now.Sub(file.checked) < 24*time.Hour {
		file.mu.Unlock()
		return
	}
	file.checked = now
	auth := file.auth
	file.mu.Unlock()
	version, err := p.latest(ctx, name)
	if err == nil {
		err = auth.SetUserAgent(ctx, codex.CLIUserAgent(name, version))
	}
	if err != nil {
		p.logger.Info("CLI version check failed", "provider", name)
	}
}

func (p *fileProvider) saveQuota(ctx context.Context, provider string, q codex.Quota) {
	p.mu.Lock()
	current := p.quotas[provider]
	current.Windows = append([]codex.QuotaWindow(nil), current.Windows...)
	p.quotas[provider] = *codex.MergeQuota(&current, q)
	p.mu.Unlock()
	if p.store == nil {
		return
	}
	changed, err := p.store.MergeQuota(ctx, provider, storedQuota(q), p.now())
	if err != nil {
		p.logger.Warn("save provider quota", "provider", provider, "error", err)
		return
	}
	if !changed {
		return
	}
	conn, err := dialProjectWake(ctx, p.project, p.wake)
	if err != nil {
		p.logger.Warn("wake after provider quota", "provider", provider, "error", err)
		return
	}
	_ = conn.Close()
}
