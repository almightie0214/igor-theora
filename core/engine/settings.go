package engine

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
)

type Settings struct {
	Retro    config.Retro
	Roles    Roles
	Limits   Limits
	RunAllow [][]string
}

func fillBriefer(roles Roles) Roles {
	if roles.Briefer.Model == "" && len(roles.Briefer.Fallback) == 0 {
		roles.Briefer = roles.Maestro
	}
	return roles
}

func fillDesigner(roles Roles) Roles {
	if roles.Designer.Model == "" && len(roles.Designer.Fallback) == 0 {
		roles.Designer = roles.Maestro
	}
	return roles
}

func validateSettings(s Settings) error {
	for name, role := range map[string]Role{"implementer": s.Roles.Implementer, "reviewer": s.Roles.Reviewer, "maestro": s.Roles.Maestro} {
		if role.ContextTokens <= 0 {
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
	return Settings{Retro: e.deps.Retro, Roles: e.deps.Roles, Limits: e.deps.Limits, RunAllow: e.deps.RunAllow}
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
	next, err := e.deps.Reload(ctx)
	if err == nil && next != nil {
		next.Roles = fillDesigner(fillBriefer(next.Roles))
		err = validateSettings(*next)
	}
	if err != nil {
		if ctx.Err() == nil {
			e.deps.Logger.Warn("settings reload rejected", "error", err)
		}
		return
	}
	if next == nil {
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
	if !reflect.DeepEqual(e.deps.RunAllow, next.RunAllow) {
		changed = append(changed, "run_allow")
	}
	if e.deps.Retro != next.Retro {
		changed = append(changed, "retro")
	}
	e.deps.Retro = next.Retro
	e.deps.Roles, e.deps.Limits, e.deps.RunAllow = next.Roles, next.Limits, next.RunAllow
	e.settingsMu.Unlock()
	if len(changed) != 0 {
		e.deps.Logger.Info("settings reloaded", "changed", changed)
	}
}
