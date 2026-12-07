// Package provider binds ordered role targets to the API accounts in the user profile.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type target struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	ServiceTier string `json:"service_tier"`
}

type Role struct {
	name     string
	targets  []target
	accounts *accounts
}

type Roles struct{ Orchestrator, Implementer, Reviewer, Assistant, Reader *Role }

func Load(home string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
	roles, err := loadRoles(home, progress, client, states)
	if err != nil {
		return Roles{}, err
	}
	for r, t := range roles.targets {
		cache := &r.accounts.catalogs
		value, loaded := cache.Load(t.Provider)
		if !loaded {
			models, err := states.LoadModels(context.Background(), t.Provider)
			if err != nil {
				return Roles{}, err
			}
			value = &catalog{models: models}
			cache.Store(t.Provider, value)
		}
		if err := t.checkModel(r.name, value.(*catalog).models[t.Model]); err != nil {
			return Roles{}, err
		}
	}
	return roles, nil
}

func loadRoles(home string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
	if states == nil {
		return Roles{}, fmt.Errorf("provider account state store is required")
	}
	data, err := os.ReadFile(filepath.Join(home, "config", "theora.json"))
	if err != nil {
		return Roles{}, err
	}
	var doc struct {
		Roles struct{ Orchestrator, Implementer, Reviewer, Assistant, Reader []target }
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Roles{}, err
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
	}
	if progress == nil {
		progress = io.Discard
	}
	dir, err := config.SecretsDir()
	if err != nil {
		return Roles{}, err
	}
	pool := &accounts{dir: dir, http: client, files: make(map[string]*account), states: states, progress: progress}
	cli := func(t target) bool { return t.Provider == "agy" || t.Provider == "claudecode" }
	skipped := 0
	apiTargets := func(targets []target) []target {
		api := slices.DeleteFunc(targets, cli)
		skipped += len(targets) - len(api)
		return api
	}
	var roles Roles
	for _, binding := range []struct {
		name     string
		targets  []target
		dest     **Role
		optional bool
	}{
		{"orchestrator", doc.Roles.Orchestrator, &roles.Orchestrator, false},
		{"implementer", doc.Roles.Implementer, &roles.Implementer, false},
		{"reviewer", doc.Roles.Reviewer, &roles.Reviewer, false},
		{"assistant", doc.Roles.Assistant, &roles.Assistant, true},
		{"reader", doc.Roles.Reader, &roles.Reader, true},
	} {
		targets := apiTargets(binding.targets)
		if len(targets) == 0 && binding.optional {
			continue
		}
		role, err := pool.role(binding.name, targets)
		if err != nil {
			return Roles{}, err
		}
		*binding.dest = role
	}
	if skipped > 0 {
		fmt.Fprintf(progress, "역할 설정에서 CLI provider 항목 %d개를 건너뜁니다.\n", skipped)
	}
	return roles, nil
}

func (pool *accounts) role(name string, list []target) (*Role, error) {
	seen := make(map[[2]string]bool)
	for _, t := range list {
		if providerPresets[t.Provider] == nil {
			return nil, fmt.Errorf("roles.%s: unknown API provider %q", name, t.Provider)
		}
		if strings.TrimSpace(t.Model) == "" || strings.TrimSpace(t.Effort) == "" {
			return nil, fmt.Errorf("roles.%s: model and effort are required", name)
		}
		if t.ServiceTier != "" && t.ServiceTier != "default" && t.Provider != "codex" {
			return nil, fmt.Errorf("roles.%s: service_tier %q requires codex", name, t.ServiceTier)
		}
		key := [2]string{t.Provider, t.Model}
		if seen[key] {
			return nil, fmt.Errorf("roles.%s: duplicate target %s/%s", name, t.Provider, t.Model)
		}
		seen[key] = true
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("roles.%s: at least one API target is required", name)
	}
	return &Role{name: name, targets: list, accounts: pool}, nil
}

func (roles Roles) targets(yield func(*Role, target) bool) {
	for _, r := range []*Role{roles.Implementer, roles.Reviewer, roles.Orchestrator, roles.Assistant, roles.Reader} {
		if r == nil {
			continue
		}
		for _, t := range r.targets {
			if !yield(r, t) {
				return
			}
		}
	}
}

// RefreshModels checks the latest catalog even if the saved one rejects a target.
func RefreshModels(ctx context.Context, home string, client *http.Client, states StateStore, filter string, out io.Writer) error {
	roles, err := loadRoles(home, os.Stderr, client, states)
	if err != nil {
		return err
	}
	return roles.refreshModels(ctx, filter, out)
}

// refreshModels visits each configured provider/model pair once across all roles.
func (roles Roles) refreshModels(ctx context.Context, filter string, out io.Writer) error {
	seen := map[[2]string]bool{}
	var failures []error
	for r, t := range roles.targets {
		key := [2]string{t.Provider, t.Model}
		if seen[key] || (filter != "" && t.Provider != filter) {
			continue
		}
		seen[key] = true
		old, info, err := r.modelInfo(ctx, t.Provider, t.Model, true)
		if err == nil {
			err = roles.checkModel(t.Provider, t.Model, info)
		}
		if err != nil {
			fmt.Fprintf(out, "%s/%s %d → 실패: %v\n", t.Provider, t.Model, old, err)
			failures = append(failures, err)
		} else {
			fmt.Fprintf(out, "%s/%s %d → %d · effort %s · tier %s\n", t.Provider, t.Model, old, info.Window, featureList(info.Efforts), featureList(info.ServiceTiers))
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("설정에 해당 모델이 없습니다: %s", filter)
	}
	return errors.Join(failures...)
}

func (roles Roles) checkModel(provider, model string, info codex.Model) error {
	for r, t := range roles.targets {
		if t.Provider == provider && t.Model == model {
			if err := t.checkModel(r.name, info); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t target) checkModel(role string, info codex.Model) error {
	unsupported := func(field, value string, supported []string) error {
		return fmt.Errorf("roles.%s: %s/%s는 %s %q를 지원하지 않습니다(지원: %s)", role, t.Provider, t.Model, field, value, featureList(supported))
	}
	if info.Efforts != nil && !slices.Contains(info.Efforts, t.Effort) {
		return unsupported("effort", t.Effort, info.Efforts)
	}
	if t.ServiceTier != "" && t.ServiceTier != "default" && info.ServiceTiers != nil && !slices.Contains(info.ServiceTiers, t.ServiceTier) {
		return unsupported("service_tier", t.ServiceTier, info.ServiceTiers)
	}
	return nil
}

func featureList(values []string) string {
	if values == nil {
		return "모름"
	}
	if len(values) == 0 {
		return "없음"
	}
	return strings.Join(values, ", ")
}

// RetryTarget restricts a fresh conflict session to one configured model.
func (r *Role) RetryTarget(answer codex.Destination, next bool) *Role {
	i := slices.IndexFunc(r.targets, func(t target) bool { return t.Provider == answer.Provider && t.Model == answer.Model })
	if i < 0 {
		return nil
	}
	if next {
		i++
	}
	if i == len(r.targets) {
		return nil
	}
	return &Role{name: r.name, targets: r.targets[i : i+1], accounts: r.accounts}
}
