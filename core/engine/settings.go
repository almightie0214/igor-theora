package engine

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

type Settings struct {
	Retro          config.Retro
	Roles          Roles
	Limits         Limits
	RunIdleTimeout time.Duration
}

func validateSettings(s Settings) error {
	for name, role := range map[string]Role{"implementer": s.Roles.Implementer, "reviewer": s.Roles.Reviewer, "maestro": s.Roles.Maestro, "briefer": s.Roles.Briefer, "curator": s.Roles.Curator, "retro": s.Roles.Retro, "checker": s.Roles.Checker, "librarian": s.Roles.Librarian} {
		if role.Model != "" && role.ContextTokens <= 0 {
			return fmt.Errorf("engine role %s ContextTokens must be positive", name)
		}
	}
	if s.Retro != (config.Retro{}) {
		if err := s.Retro.Validate(); err != nil {
			return err
		}
	}
	return validateLimits(s.Limits)
}

// Slices are replaced as whole values, never modified in place.
func (e *Engine) settings() Settings {
	e.settingsMu.Lock()
	defer e.settingsMu.Unlock()
	return e.settingsLocked()
}

func (e *Engine) settingsLocked() Settings {
	return Settings{Retro: e.deps.Retro, Roles: e.deps.Roles, Limits: e.deps.Limits, RunIdleTimeout: e.deps.RunIdleTimeout}
}

type modelSettingsKey struct{}

func (e *Engine) attemptSettings(ctx context.Context, a *attemptState) Settings {
	if a.job != nil {
		a.job.mu.Lock()
		s := a.job.runSettings
		a.job.mu.Unlock()
		if s != nil {
			return *s
		}
	}
	return e.contextSettings(ctx)
}

func (e *Engine) contextSettings(ctx context.Context) Settings {
	if s, ok := ctx.Value(modelSettingsKey{}).(Settings); ok {
		return s
	}
	return e.settings()
}

func setupRoles(roles Roles) []string {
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
	return needed
}

// A successor model stage waits without opening a run or consuming the scheduler's wake.
func (e *Engine) modelSettings(ctx context.Context, stage string) (*Settings, error) {
	if stage != "implement" && stage != "review" {
		return nil, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e.settingsMu.Lock()
		s := e.settingsLocked()
		changed := e.settingsChanged
		e.settingsMu.Unlock()
		if len(setupRoles(s.Roles)) == 0 {
			return &s, nil
		}
		e.Wake()
		if e.afterSetupWait != nil {
			e.afterSetupWait()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

func equalLimits(a, b Limits) bool {
	if !slices.Equal(a.SharedPaths, b.SharedPaths) {
		return false
	}
	a.SharedPaths, b.SharedPaths = nil, nil
	return reflect.DeepEqual(a, b)
}

func (e *Engine) reloadSettings(ctx context.Context) {
	if ctx.Err() != nil || e.deps.Reload == nil {
		return
	}
	next, version, err := e.deps.Reload(ctx)
	if err == nil {
		e.settingsMu.Lock()
		unchanged := e.settingsVersion == version
		e.settingsMu.Unlock()
		if unchanged {
			return
		}
		err = validateSettings(next)
	}
	if err != nil {
		if ctx.Err() == nil {
			e.deps.Logger.Warn("settings reload rejected", "error", err)
		}
		return
	}
	e.settingsMu.Lock()
	changed := []string{}
	if !reflect.DeepEqual(e.deps.Roles, next.Roles) {
		changed = append(changed, "roles")
	}
	if !equalLimits(e.deps.Limits, next.Limits) {
		changed = append(changed, "limits")
	}
	if e.deps.RunIdleTimeout != next.RunIdleTimeout {
		changed = append(changed, "run_idle_timeout")
	}
	if e.deps.Retro != next.Retro {
		changed = append(changed, "retro")
	}
	e.settingsVersion = version
	e.deps.Retro = next.Retro
	e.deps.Roles, e.deps.Limits, e.deps.RunIdleTimeout = next.Roles, next.Limits, next.RunIdleTimeout
	close(e.settingsChanged)
	e.settingsChanged = make(chan struct{})
	e.settingsMu.Unlock()
	if len(changed) != 0 {
		e.deps.Logger.Info("settings reloaded", "changed", changed)
	}
}
