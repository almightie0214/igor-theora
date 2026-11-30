package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
const errRunUpstreamIncomplete runConfigurationFault = "project.branch의 upstream이 완전하지 않다: branch.<b>.remote·merge와 추적 ref를 맞춘다"

func runConfigurationError(err error) bool {
	return errors.Is(err, errRunGateInvalid) || errors.Is(err, errRunContextInvalid) || errors.Is(err, errRunHarnessMissing) || errors.Is(err, errRunHarnessUnreadable) || errors.Is(err, errRunUpstreamIncomplete)
}

func startRun(ctx context.Context, a arguments, out, stderr io.Writer, logger *slog.Logger) (int, error) {
	if a.child {
		if err := checkChildExecution(ctx, a.project); err != nil {
			return runChild(ctx, a.project, err)
		}
		return runChild(ctx, a.project, runHost(ctx, a, logger))
	}
	return runCommand(ctx, a, out, stderr, logger)
}

func runHosting(ctx context.Context, repo hostingRepository, cfg config.Config, logger *slog.Logger, checkGh func(context.Context, string) error) (engine.Hosting, string, error) {
	remote, reason, err := hostingEnabled(ctx, repo, cfg, checkGh)
	enabled := reason == "" && err == nil
	mode := "off"
	if enabled {
		mode = "on"
	}
	loggedRemote := remote
	if loggedRemote == "" {
		loggedRemote = "none"
	}
	logger.Info(fmt.Sprintf("upstream: %s; hosting: %s; hosting_reason: %s", loggedRemote, mode, reason))
	if err != nil {
		return nil, reason, err
	}
	var hosting engine.Hosting
	if enabled {
		hosting = gitops.GitHub{ProjectPath: cfg.Project.Path}
	}
	return hosting, reason, nil
}

func hostingEnabled(ctx context.Context, repo hostingRepository, cfg config.Config, checkGh func(context.Context, string) error) (string, string, error) {
	remote, exists, err := repo.Upstream(ctx, cfg.Project.Branch)
	if err != nil {
		return "", "", err
	}
	if !exists {
		return "", "no_upstream", nil
	}
	if _, err := repo.GitHubRepo(ctx, remote); err != nil {
		if ctx.Err() != nil {
			return remote, "", ctx.Err()
		}
		return remote, "not_github", nil
	}
	if err := checkGh(ctx, cfg.Project.Path); err != nil {
		if ctx.Err() != nil {
			return remote, "", ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return remote, "gh_missing", nil
		}
		return remote, "gh_login", nil
	}
	return remote, "", nil
}

func (h *engineHost) buildProject(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return engine.Deps{}, nil, err
	}
	var live func(string) (map[string]int, error)
	if h.reader != nil {
		live = h.reader.liveWindows(ctx)
	}
	deps, reason, err := assembleProjectDeps(ctx, cfg, logger, s, func() *fileProvider { return h.provider }, h.judge, live, h.ghOnce)
	deps.Embedder = h.embedder
	h.setHostingReason(strings.ToLower(cfg.Project.Path), reason)
	if err == nil {
		err = attachTheoraRules(ctx, &deps)
	}
	if err != nil {
		return engine.Deps{}, nil, errors.Join(err, s.Close())
	}
	return deps, s.Close, nil
}

// gh login is per machine, not per project: one success covers every project this engine admits.
// Failures are not kept, so retryHosting and later projects still see a fresh login.
func (h *engineHost) ghOnce(ctx context.Context, project string) error {
	if h.ghOK {
		return nil
	}
	err := h.checkGh(ctx, project)
	h.ghOK = err == nil
	return err
}

func (h *engineHost) setHostingReason(key, reason string) {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	row := h.states[key]
	row.HostingReason = reason
	h.states[key] = row
}

func (h *engineHost) retryHosting(ctx context.Context, key string, p *hostProject) {
	cfg := config.Config{Project: config.Project{Path: p.entry.Path, Branch: p.deps.Branch}}
	repo, err := gitops.Open(ctx, p.entry.Path, p.deps.Branch)
	if err != nil {
		h.logger.Warn("recheck hosting", "project", p.entry.Path, "error", err)
		return
	}
	_, reason, err := hostingEnabled(ctx, repo, cfg, h.checkGh)
	if err != nil {
		h.logger.Warn("recheck hosting", "project", p.entry.Path, "error", err)
		return
	}
	if reason == "" {
		h.leave(key, p)
	} else {
		h.setHostingReason(key, reason)
	}
}

func ghAuthStatus(ctx context.Context, project string) error {
	executable, err := gitops.Executable("gh")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, executable, "auth", "status")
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
	dir, err := config.SecretsDir()
	if err != nil {
		return err
	}
	before := accountFiles(dir, provider)
	if command == "logout" {
		if err := logoutAccount(project, provider, account); err != nil {
			return err
		}
		wakeAccountProjects(project, dir, provider, before)
		return nil
	}
	login := func(ctx context.Context, path string) error {
		return loginProvider(ctx, provider, path, out, codex.LoginOptions{}, codex.DeviceOptions{})
	}
	if len(logins) > 0 {
		login = logins[0]
	}
	if err := loginAccount(ctx, provider, account, project, login, createMarker); err != nil {
		return err
	}
	wakeAccountProjects(project, dir, provider, before)
	return nil
}

func wakeAccountProjects(project, dir, provider string, before []string) {
	connectProjectWake(project, "")
	if !slices.Equal(before, accountFiles(dir, provider)) {
		accountChanged(dir)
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

// live nil fetches model lists for this project alone.
func assembleProjectDeps(ctx context.Context, cfg config.Config, logger *slog.Logger, s *store.Store, newProvider func() *fileProvider, judge engine.Judge, live func(string) (map[string]int, error), checks ...func(context.Context, string) error) (deps engine.Deps, hostingReason string, err error) {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	if err := logContractSources(cfg.Project, logger); err != nil {
		return engine.Deps{}, "", err
	}
	repo, err := gitops.Open(ctx, cfg.Project.Path, cfg.Project.Branch)
	if err != nil {
		return engine.Deps{}, "", err
	}
	complete, err := ensureUpstream(ctx, repo, cfg.Project.Path, cfg.Project.Branch)
	if err == nil && !complete {
		// Project add sets the upstream up; a later broken link is the user's, so work continues on the local branch.
		logger.Warn("upstream incomplete; continuing on the local branch", "branch", cfg.Project.Branch)
		complete, err = repo.AttachLocalOrigin(ctx, cfg.Project.Path, cfg.Project.Branch)
	}
	if err != nil {
		return engine.Deps{}, "", err
	}
	if !complete {
		return engine.Deps{}, "", errRunUpstreamIncomplete
	}
	checkGh := ghAuthStatus
	if len(checks) > 0 {
		checkGh = checks[0]
	}
	hosting, hostingReason, err := runHosting(ctx, repo, cfg, logger, checkGh)
	if err != nil {
		return engine.Deps{}, hostingReason, err
	}
	if err := requireRunGate(ctx, repo, logger); err != nil {
		return engine.Deps{}, hostingReason, err
	}
	provider := newProvider()
	available := roleProviders(ctx, provider.client)
	if live == nil {
		live = liveRoleWindows(ctx, func(name string) (*codex.Client, error) { return provider.client(ctx, name) })
	}
	roles, err := runRoles(ctx, cfg.Roles, cfg.Models, available, live, logger)
	if err != nil {
		return engine.Deps{}, hostingReason, err
	}
	deps = engine.Deps{
		StateChanged: func() { sendChange(cfg.Project.Path, []string{"run.state"}) },
		Judge:        judge, Hosting: hosting,
		Embedder: liveEmbedder{dir: secretsDir(), settings: cfg.Retrieval},
		Store:    s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{}, Logger: logger,
		MeasureDuplicates: measureDuplicates,
		Screenshot: func(ctx context.Context, url, png string, width, height int) error {
			browser := uicheckBrowser()
			if browser == "" {
				return errors.New("no headless browser")
			}
			return uicheckCapture(ctx, browser, url, png, width, height)
		},
		Limits: engineLimits(cfg), RunIdleTimeout: time.Duration(cfg.Tools.RunIdleTimeout),
		Roles: roles, Retro: cfg.Retro,
		ChatKeepMinutes: func() int { return cfg.Cache.ChatMinutes },
		TaskChatDefaults: func(ctx context.Context) (string, string, error) {
			return taskChatDefaults(cfg.Project.Path)
		},
		ProjectPath: cfg.Project.Path, Branch: cfg.Project.Branch, RoleContractsDir: cfg.Project.RoleContracts, HarnessContract: cfg.Project.HarnessContract,
	}
	return deps, hostingReason, nil
}

func logContractSources(project config.Project, logger *slog.Logger) error {
	sources, err := engine.ContractSources(project.Path, project.RoleContracts, project.HarnessContract)
	if err != nil {
		return err
	}
	file := project.HarnessContract
	if err := openHarnessFile(file); err != nil {
		return err
	}
	attrs := []any{"harness_file", file}
	for _, name := range []string{"harness", "implementer", "reviewer", "designer", "retro", "checker", "librarian"} {
		attrs = append(attrs, name, sources[name])
	}
	if source := sources["project_rules"]; source != "" {
		attrs = append(attrs, "project_rules", source)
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

func runRoles(ctx context.Context, roles config.Roles, models config.Models, available map[string]bool, live func(string) (map[string]int, error), logger *slog.Logger) (engine.Roles, error) {
	if err := ctx.Err(); err != nil {
		return engine.Roles{}, err
	}
	roles = availableRoles(roles, available)
	catalog, err := runRoleCatalog(ctx, roles, models, live, logger)
	if err != nil {
		return engine.Roles{}, err
	}
	var result engine.Roles
	for _, entry := range []struct {
		name string
		role config.Role
		dest *engine.Role
	}{{"implementer", roles.Implementer, &result.Implementer}, {"reviewer", roles.Reviewer, &result.Reviewer}, {"retro", roles.Retro, &result.Retro}, {"checker", roles.Checker, &result.Checker}, {"librarian", roles.Librarian, &result.Librarian}} {
		if entry.role.Provider == "" {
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

func requireRunGate(ctx context.Context, repo gateRepository, logger *slog.Logger) error {
	head, err := repo.IntegrationHead(ctx)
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
		MaxParallelTasks: l.MaxParallelTasks,
		NoProgressWindow: l.NoProgressWindow, CompactionPercent: l.CompactionPercent,
		RunTimeout: 15 * time.Minute, HumanWait: time.Duration(l.HumanWait),
		ProviderBackoffInitial: time.Duration(l.ProviderBackoffInitial), ProviderBackoffMax: time.Duration(l.ProviderBackoffMax),
	}
}

type fileProvider struct {
	mu         sync.Mutex
	files      map[string]*providerFile
	cli        map[string]*codex.CLIClient
	agy        *agySlot
	agyClients map[string]*codex.CLIClient
	agyQuotaMu sync.Mutex
	agyStamp   time.Time
	dir        string
	project    string
	order      accountOrderCache
	state      accountsState
	statePath  string
	logger     *slog.Logger
	store      *store.Store
	wake       string
	now        func() time.Time
	latest     func(context.Context, string) (string, error)
	portalBase string // empty reads codex.HivePortalBase; a test owns its own value
	quotas     map[string]codex.Quota
	credits    creditsCache
	skipping   map[string]codex.QuotaWindow
	queried    map[string]time.Time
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
	return newFileProviderState(project, filepath.Join(filepath.Dir(settingsDir()), "data", "accounts.state"), logger, now)
}

func newFileProviderState(project, statePath string, logger *slog.Logger, now func() time.Time) *fileProvider {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	p := &fileProvider{files: make(map[string]*providerFile), dir: secretsDir(), project: project, logger: logger, now: now,
		statePath: statePath,
		latest:    func(ctx context.Context, name string) (string, error) { return codex.LatestCLIVersion(ctx, name) },
		quotas:    make(map[string]codex.Quota), skipping: make(map[string]codex.QuotaWindow), queried: make(map[string]time.Time)}
	for _, provider := range codex.Providers {
		p.files[provider.ID] = &providerFile{path: authPath(provider.ID)}
	}
	p.cli = make(map[string]*codex.CLIClient)
	for _, provider := range config.CLIProviders {
		p.cli[provider] = &codex.CLIClient{Provider: provider, StartAgent: startCLIAgent, IdleTimeout: time.Duration(config.Default("", "").Tools.RunIdleTimeout)}
	}
	if codex.CLISlotSupported {
		p.agy = newAgySlot(p.dir)
		p.agy.wake = func() { accountChanged(p.dir); connectProjectWake(p.project, p.wake) }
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
	tried := make(map[string]bool)
	var lastErr error
	lastKey := name
	for {
		if err := ctx.Err(); err != nil {
			return nil, lastKey, err
		}
		file, key, _ := p.nextAccount(name, "", tried)
		if file == nil {
			if lastErr != nil {
				return nil, lastKey, lastErr
			}
			return nil, name, &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", name, name)}
		}
		client, err := p.loadClient(name, file)
		if err != nil {
			// Setup and catalog reads need any connected account, not only the first file (§8.4).
			tried[key+"\x00"] = true
			lastErr, lastKey = err, key
			continue
		}
		p.updateUserAgent(ctx, name, file)
		return client, key, nil
	}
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
	before := p.quotas[provider]
	current := before
	current.Windows = append([]codex.QuotaWindow(nil), current.Windows...)
	p.quotas[provider] = *codex.MergeQuota(&current, q)
	changed := !sameQuota(before, p.quotas[provider])
	p.mu.Unlock()
	if changed {
		defer accountChanged(p.dir)
	}
	if p.store == nil {
		return
	}
	stored, err := p.store.MergeQuota(ctx, provider, storedQuota(q), p.now())
	if err != nil {
		p.logger.Warn("save provider quota", "provider", provider, "error", err)
		return
	}
	if !stored {
		return
	}
	conn, err := dialProjectWake(ctx, p.project, p.wake)
	if err != nil {
		p.logger.Warn("wake after provider quota", "provider", provider, "error", err)
		return
	}
	_ = conn.Close()
}
