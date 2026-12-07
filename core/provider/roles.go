// Package provider binds ordered role targets to the API accounts in the user profile.
package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type Role struct {
	targets  []config.Target
	accounts *accounts
}

type Roles struct{ Orchestrator, Implementer, Reviewer, Assistant, Reader *Role }

func Load(home string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
	if states == nil {
		return Roles{}, fmt.Errorf("provider account state store is required")
	}
	configured, err := config.ReadRoles(home)
	if err != nil {
		return Roles{}, err
	}
	if err := CheckRoles(configured); err != nil {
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
	bind := func(targets []config.Target) *Role {
		if len(targets) == 0 {
			return nil
		}
		return &Role{targets: targets, accounts: pool}
	}
	return Roles{
		Orchestrator: bind(configured.Orchestrator), Implementer: bind(configured.Implementer),
		Reviewer: bind(configured.Reviewer), Assistant: bind(configured.Assistant), Reader: bind(configured.Reader),
	}, nil
}

func CheckRoles(roles config.Roles) error {
	for name, targets := range roles.All() {
		if len(targets) == 0 && name != "assistant" && name != "reader" {
			return fmt.Errorf("roles.%s: 첫 번째 대상이 필요합니다", name)
		}
		seen := map[[2]string]bool{}
		for i, t := range targets {
			key := [2]string{t.Provider, t.Model}
			var reason string
			switch {
			case providerPresets[t.Provider] == nil:
				reason = fmt.Sprintf("알 수 없는 provider %q", t.Provider)
			case strings.TrimSpace(t.Model) == "" || strings.TrimSpace(t.Effort) == "":
				reason = "model과 effort가 필요합니다"
			case t.ServiceTier != "" && t.Provider != "codex":
				reason = "service_tier는 codex만 설정할 수 있습니다"
			case seen[key]:
				reason = fmt.Sprintf("중복 대상 %s/%s", t.Provider, t.Model)
			}
			if reason != "" {
				return fmt.Errorf("roles.%s: %d번째 대상: %s", name, i+1, reason)
			}
			seen[key] = true
		}
	}
	return nil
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
	i := slices.IndexFunc(r.targets, func(t config.Target) bool { return t.Provider == answer.Provider && t.Model == answer.Model })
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
