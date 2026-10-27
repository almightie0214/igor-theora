package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// Updates admission immediately, even while another task is still executing; a successful response resets outage backoff.
type observedProvider struct {
	engine  *Engine
	task    string
	run     int64
	stage   string
	model   *Role
	version *uint64
}

type authView struct {
	version uint64
	sources []string
	stamps  map[string]time.Time
}

func (p observedProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	if req.Refresh {
		return p.engine.deps.Provider.Complete(ctx, req)
	}
	version := p.version
	if version == nil {
		current := p.engine.settings().version
		version = &current
	}
	req.SettingsVersion = version
	view := authView{version: *version, sources: authProviders(req.Provider, req.Fallback)}
	view.stamps = authStamps(view.sources)
	resp, err := p.engine.deps.Provider.Complete(ctx, req)
	for _, used := range resp.AuthUses {
		if view.stamps != nil && !used.Stamp.IsZero() && authFileMatches(used.File, view.sources) {
			view.stamps[used.File] = used.Stamp
		}
	}
	p.recordResult(ctx, req, resp, err, view)
	return resp, err
}

func (p observedProvider) recordResult(ctx context.Context, req codex.Request, resp codex.Response, err error, view authView) {
	p.engine.providerMu.Lock()
	defer p.engine.providerMu.Unlock()
	e := p.engine
	if err == nil && resp.Status == "completed" {
		e.backoff = 0
		e.startAfter = time.Time{}
	}
	if errors.Is(err, codex.ErrProviderUnavailable) {
		l := e.settings().Limits
		e.backoff = min(e.backoff*2, l.ProviderBackoffMax)
		if e.backoff == 0 {
			e.backoff = l.ProviderBackoffInitial
		}
		e.startAfter = e.deps.Clock.Now().Add(e.backoff)
		timerCtx := e.runCtx
		if timerCtx == nil {
			timerCtx = ctx
		}
		e.wakeAfter(timerCtx, e.backoff)
	}
	if err == nil && resp.Status != "completed" && resp.Status != "failed" {
		if e.authPending == nil {
			e.authPending = make(map[int64]authView)
		}
		e.authPending[p.run] = view
	} else {
		delete(e.authPending, p.run)
	}
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		e.observeAuth(p.task, p.run, p.stage, req.Provider, err, view, p.model)
	} else if resp.Status == "failed" && resp.ErrorCode != "context_length_exceeded" {
		e.observeAuth(p.task, p.run, p.stage, req.Provider, errors.New(resp.Error), view, p.model)
	}
}

// All auth state is accessed while holding providerMu.
func (e *Engine) observeAuth(task string, run int64, stage, provider string, cause error, view authView, model *Role) {
	if e.authNotified == nil {
		e.authNotified = make(map[int64]bool)
	}
	// Even stale replies must suppress the run's later cleanup pause.
	e.authNotified[run] = true
	current := e.settings().version
	if view.version != current || authChanged(view.stamps, authStamps(view.sources)) {
		return
	}
	if e.authPaused && !e.authCurrent(current) {
		e.clearAuth()
	}
	e.setAuth(task, run, stage, provider, cause, view, model)
}

func (e *Engine) pauseAuth(task string, run int64, stage string, cause error, models ...*Role) {
	view, pending := e.authPending[run]
	delete(e.authPending, run)
	// The request already paused admission; cleanup may arrive after the file changed and canStart lifted that pause, so do not pause again for this run.
	if e.authNotified[run] {
		delete(e.authNotified, run)
		return
	}
	if pending {
		var model *Role
		if len(models) > 0 {
			model = models[0]
		}
		e.observeAuth(task, run, stage, view.sources[0], cause, view, model)
		delete(e.authNotified, run)
		return
	}
	// Agent-level rejections without a response use the stage's configured provider.
	roles := e.settings().Roles
	provider := roles.Implementer.Provider
	switch stage {
	case "review", "release", "land", "goal_review", "design_review", "grade":
		provider = roles.Reviewer.Provider
	}
	if stage == "maestro" {
		provider = roles.Maestro.Provider
	}
	if stage == "brief" {
		provider = roles.Briefer.Provider
	}
	if stage == "curate" {
		provider = roles.Curator.Provider
	}
	if stage == "retro" {
		provider = roles.Retro.Provider
	}
	if stage == "check" {
		provider = roles.Checker.Provider
	}
	if stage == "wiki" {
		provider = roles.Librarian.Provider
	}
	if len(models) > 0 && models[0] != nil {
		provider = models[0].Provider
	}
	e.stopForAuth(task, run, stage, provider, cause, models...)
}

func (e *Engine) stopForAuth(task string, run int64, stage, provider string, cause error, models ...*Role) {
	version := e.settings().version
	if e.authPaused {
		if e.authCurrent(version) {
			return
		}
		e.clearAuth()
	}
	var model *Role
	if len(models) > 0 {
		model = models[0]
	}
	e.authStage, e.authModel = stage, model
	view := authView{version: version, sources: authProviders(provider, e.authRole().Fallback)}
	view.stamps = authStamps(view.sources)
	e.setAuth(task, run, stage, provider, cause, view, model)
}

func (e *Engine) setAuth(task string, run int64, stage, provider string, cause error, view authView, model *Role) {
	if e.authPaused {
		return
	}
	if provider == "" {
		provider = "codex"
	}
	e.authPaused, e.authProvider, e.authStage, e.authModel = true, provider, stage, model
	e.authVersion, e.authSources, e.authStamps = view.version, view.sources, view.stamps
	e.stateAuth(true, provider)
	e.deps.Logger.Warn("provider rejected; fix auth (theora login) or roles model", "task", task, "run", run, "stage", stage, "error", cause.Error())
}

func (e *Engine) clearAuth() {
	e.authPaused = false
	e.stateAuth(false, "")
}

func (e *Engine) clearRunAuth(run int64, keepNotified bool) {
	e.providerMu.Lock()
	if !keepNotified {
		delete(e.authNotified, run)
	}
	delete(e.authPending, run)
	e.providerMu.Unlock()
}

func (e *Engine) authCurrent(version uint64) bool {
	if version != e.authVersion {
		return false
	}
	current := authStamps(e.authSources)
	if e.authStamps == nil && current != nil {
		e.authStamps = current
	}
	return !authChanged(e.authStamps, current)
}

func (e *Engine) authRole() Role {
	if e.authModel != nil {
		return *e.authModel
	}
	roles := e.settings().Roles
	switch e.authStage {
	case "review", "release", "land", "goal_review", "design_review", "grade":
		return roles.Reviewer
	case "maestro":
		return roles.Maestro
	case "brief":
		return roles.Briefer
	case "retro":
		return roles.Retro
	case "check":
		return roles.Checker
	case "wiki":
		return roles.Librarian
	case "curate":
		return roles.Curator
	default:
		return roles.Implementer
	}
}

func authProviders(provider string, targets []codex.Target) []string {
	if provider == "" {
		provider = "codex"
	}
	sources := []string{provider}
	for _, target := range targets {
		if target.Provider != "" {
			sources = append(sources, target.Provider)
		}
	}
	return sources
}

func authFileMatches(file string, sources []string) bool {
	for _, provider := range sources {
		if file == provider+"-auth.json" {
			return true
		}
		if strings.HasPrefix(file, provider+"-auth-") && strings.HasSuffix(file, ".json") {
			digits := strings.TrimSuffix(strings.TrimPrefix(file, provider+"-auth-"), ".json")
			n, err := strconv.Atoi(digits)
			if err == nil && n >= 2 && strconv.Itoa(n) == digits {
				return true
			}
		}
	}
	return false
}

// Nil means the directory could not be observed, not an empty list of credentials.
func authStamps(sources []string) map[string]time.Time {
	dir, err := config.SettingsDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil
	}
	stamps := make(map[string]time.Time)
	for _, entry := range entries {
		if entry.IsDir() || !authFileMatches(entry.Name(), sources) {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, entry.Name()))
		if err != nil {
			stamps[entry.Name()] = time.Time{}
		} else if info.Mode().IsRegular() {
			stamps[entry.Name()] = info.ModTime()
		}
	}
	return stamps
}

func authChanged(before, current map[string]time.Time) bool {
	if before == nil || current == nil {
		return false
	}
	for file, stamp := range current {
		if stamp.IsZero() {
			continue
		}
		old, present := before[file]
		if present && old.IsZero() {
			before[file] = stamp
			continue
		}
		if !present || !stamp.Equal(old) {
			return true
		}
	}
	return false
}

func (e *Engine) canStart() bool {
	e.providerMu.Lock()
	defer e.providerMu.Unlock()
	e.settingsMu.Lock()
	roles, version := e.deps.Roles, e.settingsVersion
	e.settingsMu.Unlock()
	needed := setupRoles(roles)
	e.stateSetup(needed)
	if e.authPaused {
		if e.authCurrent(version) {
			return false
		}
		e.clearAuth()
	}
	return len(needed) == 0 && !e.deps.Clock.Now().Before(e.startAfter)
}
