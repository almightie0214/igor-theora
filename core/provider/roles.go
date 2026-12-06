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
	targets  []target
	accounts *accounts
}

type Roles struct{ Orchestrator, Implementer, Reviewer, Assistant, Reader *Role }

func Load(home string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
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
	return &Role{targets: list, accounts: pool}, nil
}

// RefreshModels visits each configured provider/model pair once across all roles.
func (roles Roles) RefreshModels(ctx context.Context, filter string, out io.Writer) error {
	seen := map[[2]string]bool{}
	var failures []error
	for _, r := range []*Role{roles.Implementer, roles.Reviewer, roles.Orchestrator, roles.Assistant, roles.Reader} {
		if r == nil {
			continue
		}
		for _, t := range r.targets {
			key := [2]string{t.Provider, t.Model}
			if seen[key] || (filter != "" && t.Provider != filter) {
				continue
			}
			seen[key] = true
			old, size, err := r.RefreshWindow(ctx, t.Provider, t.Model)
			if err != nil {
				fmt.Fprintf(out, "%s/%s %d → 실패: %v\n", t.Provider, t.Model, old, err)
				failures = append(failures, err)
			} else {
				fmt.Fprintf(out, "%s/%s %d → %d\n", t.Provider, t.Model, old, size)
			}
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("설정에 해당 모델이 없습니다: %s", filter)
	}
	return errors.Join(failures...)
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
	return &Role{targets: r.targets[i : i+1], accounts: r.accounts}
}
