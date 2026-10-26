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
	engine *Engine
	task   string
	run    int64
	stage  string
	model  *Role
}

func (p observedProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	resp, err := p.engine.deps.Provider.Complete(ctx, req)
	if req.Refresh {
		return resp, err
	}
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
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		e.observeAuth(p.task, p.run, p.stage, req.Provider, err, p.model)
	} else if resp.Status == "failed" && resp.ErrorCode != "context_length_exceeded" {
		e.observeAuth(p.task, p.run, p.stage, req.Provider, errors.New(resp.Error), p.model)
	}
	return resp, err
}

// All auth state is accessed while holding providerMu.
func (e *Engine) observeAuth(task string, run int64, stage, provider string, cause error, models ...*Role) {
	e.stopForAuth(task, run, stage, provider, cause, models...)
	if e.authNotified == nil {
		e.authNotified = make(map[int64]bool)
	}
	e.authNotified[run] = true
}

func (e *Engine) pauseAuth(task string, run int64, stage string, cause error, models ...*Role) {
	// The request already paused admission; cleanup may arrive after the file changed and canStart lifted that pause, so do not pause again for this run.
	if e.authNotified[run] {
		delete(e.authNotified, run)
		return
	}
	// Agent-level rejections are not request failures; each stage uses its configured provider for every call.
	roles := e.settings().Roles
	provider := roles.Implementer.Provider
	if stage == "review" || stage == "release" || stage == "land" || stage == "goal_review" || stage == "design_review" {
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
	if len(models) > 0 && models[0] != nil {
		provider = models[0].Provider
	}
	e.stopForAuth(task, run, stage, provider, cause, models...)
}

func (e *Engine) stopForAuth(task string, run int64, stage, provider string, cause error, models ...*Role) {
	if e.authPaused {
		return
	}
	if provider == "" {
		provider = "codex"
	}
	e.authPaused = true
	e.authProvider = provider
	e.authStage = stage
	e.authModel = nil
	if len(models) > 0 {
		e.authModel = models[0]
	}
	e.authStamp = e.authTime()
	e.settingsMu.Lock()
	e.authVersion = e.settingsVersion
	e.settingsMu.Unlock()
	e.stateAuth(true, provider)
	e.deps.Logger.Warn("provider rejected; fix auth (theora login) or roles model", "task", task, "run", run, "stage", stage, "error", cause.Error())
}

func (e *Engine) authTime() time.Time {
	role := e.authRole()
	latest := e.providerAuthTime(e.authProvider)
	for _, target := range role.Fallback {
		if stamp := e.providerAuthTime(target.Provider); stamp.After(latest) {
			latest = stamp
		}
	}
	return latest
}

func (e *Engine) authRole() Role {
	if e.authModel != nil {
		return *e.authModel
	}
	roles := e.settings().Roles
	switch e.authStage {
	case "review", "release", "land", "goal_review", "design_review":
		return roles.Reviewer
	case "maestro":
		return roles.Maestro
	case "brief":
		return roles.Briefer
	case "retro":
		return roles.Retro
	case "check":
		return roles.Checker
	case "curate":
		return roles.Curator
	default:
		return roles.Implementer
	}
}

func (e *Engine) providerAuthTime(provider string) time.Time {
	if provider == "" {
		provider = "codex"
	}
	dir, err := config.SettingsDir()
	if err != nil {
		return time.Time{}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}
	}
	var latest time.Time
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		file := entry.Name()
		if file != provider+"-auth.json" {
			if !strings.HasPrefix(file, provider+"-auth-") || !strings.HasSuffix(file, ".json") {
				continue
			}
			digits := strings.TrimSuffix(strings.TrimPrefix(file, provider+"-auth-"), ".json")
			n, err := strconv.Atoi(digits)
			if err != nil || n < 2 || strconv.Itoa(n) != digits {
				continue
			}
		}
		info, err := os.Stat(filepath.Join(dir, file))
		if err == nil && info.Mode().IsRegular() && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return latest
}

func (e *Engine) canStart() bool {
	e.providerMu.Lock()
	defer e.providerMu.Unlock()
	e.settingsMu.Lock()
	roles, version := e.deps.Roles, e.settingsVersion
	e.settingsMu.Unlock()
	var needed []string
	for _, entry := range []struct {
		name string
		role Role
	}{
		{"implementer", roles.Implementer}, {"reviewer", roles.Reviewer},
		{"maestro", roles.Maestro}, {"briefer", roles.Briefer},
	} {
		if entry.role.Model == "" {
			needed = append(needed, entry.name)
		}
	}
	e.stateSetup(needed)
	if e.authPaused {
		stamp := e.authTime()
		if version == e.authVersion && (stamp.IsZero() || stamp.Equal(e.authStamp)) {
			return false
		}
		e.authPaused = false
		e.stateAuth(false, "")
	}
	return len(needed) == 0 && !e.deps.Clock.Now().Before(e.startAfter)
}
