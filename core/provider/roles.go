// Package provider binds ordered role targets to the API accounts in the user profile.
package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type Role struct {
	name     string
	targets  []config.Target
	accounts *accounts
}

type Roles struct {
	Orchestrator, Implementer, Reviewer, Assistant, Reader *Role
	judge                                                  *Role
	pool                                                   *accounts
}

// Chat binds the model a conversation chose. Like roles.assistant it has one target and no fallback.
func (roles Roles) Chat(t config.Target) *Role {
	return roles.Target("assistant", t)
}

func (roles Roles) Target(name string, t config.Target) *Role {
	return &Role{name: name, targets: []config.Target{t}, accounts: roles.pool}
}

func Load(home, profile string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
	if states == nil {
		return Roles{}, fmt.Errorf("provider account state store is required")
	}
	configured, err := ReadCheckedRoles(home)
	if err != nil {
		return Roles{}, err
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
	}
	if progress == nil {
		progress = io.Discard
	}
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return Roles{}, err
	}
	if err := states.ApplyModelWindows(context.Background()); err != nil {
		return Roles{}, err
	}
	pool := &accounts{dir: dir, http: client, files: make(map[string]*account), states: states, progress: progress}
	bind := func(name string, targets []config.Target) *Role {
		if len(targets) == 0 {
			return nil
		}
		return &Role{name: name, targets: targets, accounts: pool}
	}
	return Roles{
		Orchestrator: bind("orchestrator", configured.Orchestrator), Implementer: bind("implementer", configured.Implementer),
		Reviewer: bind("reviewer", configured.Reviewer), Assistant: bind("assistant", configured.Assistant), Reader: bind("reader", configured.Reader),
		judge: bind("judge", configured.Judge), pool: pool,
	}, nil
}

func ReadCheckedRoles(home string) (config.Roles, error) {
	roles, err := config.ReadRoles(home)
	if err != nil {
		return roles, err
	}
	if err := CheckRoles(roles); err != nil {
		return roles, fmt.Errorf("%s: %w", filepath.Join(home, "config", "theora.json"), err)
	}
	return roles, nil
}

func CheckRoles(roles config.Roles) error {
	windows := map[[2]string]int{}
	for name, targets := range roles.All() {
		if len(targets) == 0 && name != "assistant" && name != "reader" && name != "judge" {
			return fmt.Errorf("roles.%s: 첫 번째 대상이 필요합니다", name)
		}
		// The assistant answers a person directly, so it never falls back to another model.
		if name == "assistant" && len(targets) > 1 {
			return fmt.Errorf("roles.assistant: 대화 도우미는 대상 하나만 둡니다. 대상 %d개 중 쓸 하나만 남기세요", len(targets))
		}
		seen := map[[2]string]bool{}
		for i, t := range targets {
			key := [2]string{t.Provider, t.Model}
			reason := targetProblem(name, t, seen[key], windows[key])
			if reason != "" {
				return fmt.Errorf("roles.%s: %d번째 대상: %s", name, i+1, reason)
			}
			seen[key] = true
			if t.ContextWindow > 0 {
				windows[key] = t.ContextWindow
			}
		}
	}
	return nil
}

// targetProblem checks one target; window is the context_window another role gave the same model.
func targetProblem(role string, t config.Target, duplicate bool, window int) string {
	p, known := codex.ProviderByID(t.Provider)
	switch {
	case !validThresholds(role, t.Thresholds):
		return "thresholds는 판정 대상에 0에서 1 사이로 설정해야 합니다"
	case !known:
		return fmt.Sprintf("알 수 없는 provider %q", t.Provider)
	case p.JudgeOnly && role != "judge":
		return p.Name + "은 판정 역할에서만 사용할 수 있습니다"
	case strings.TrimSpace(t.Model) == "" || !p.JudgeOnly && strings.TrimSpace(t.Effort) == "":
		return "model과 effort가 필요합니다"
	case t.ServiceTier != "" && t.Provider != "codex":
		return "service_tier는 codex만 설정할 수 있습니다"
	case duplicate:
		return fmt.Sprintf("중복 대상 %s/%s", t.Provider, t.Model)
	case t.ContextWindow < 0:
		return "context_window는 0보다 커야 합니다"
	case t.ContextWindow > 0 && window > 0 && window != t.ContextWindow:
		return fmt.Sprintf("%s/%s의 context_window가 다른 역할(%d)과 다릅니다", t.Provider, t.Model, window)
	}
	return ""
}

func validThresholds(role string, th *config.Thresholds) bool {
	if th == nil {
		return true
	}
	for _, v := range []*float64{th.Net, th.MCP, th.ReadOnly, th.Risk, th.Asked} {
		if v != nil && (*v < 0 || *v > 1) {
			return false
		}
	}
	return role == "judge"
}

func (roles Roles) targets(yield func(*Role, config.Target) bool) {
	for _, r := range []*Role{roles.Implementer, roles.Reviewer, roles.Orchestrator, roles.Assistant, roles.Reader, roles.judge} {
		if r == nil {
			continue
		}
		for _, t := range r.targets {
			if p, _ := codex.ProviderByID(t.Provider); p.JudgeOnly {
				continue
			}
			if !yield(r, t) {
				return
			}
		}
	}
}

// RefreshModels takes one before-and-after snapshot per provider across all roles
// and reports targets the fresh catalog rejects.
func (roles Roles) RefreshModels(ctx context.Context, filter string, out io.Writer) error {
	seen := map[[2]string]bool{}
	byProvider := map[string]modelRefresh{}
	var failures []error
	for _, t := range roles.targets {
		key := [2]string{t.Provider, t.Model}
		if seen[key] || (filter != "" && t.Provider != filter) {
			continue
		}
		seen[key] = true
		catalog, ok := byProvider[t.Provider]
		if !ok {
			catalog = roles.pool.refreshSnapshot(ctx, t.Provider)
			byProvider[t.Provider] = catalog
		}
		old := catalog.before[t.Model].Window
		info, note, err := roles.refreshedModel(t, catalog)
		if err != nil {
			fmt.Fprintf(out, "%s/%s %d → 실패: %s%s\n", t.Provider, t.Model, old, strings.Join(strings.Fields(err.Error()), " "), note)
			failures = append(failures, err)
		} else {
			efforts := featureList(info.Efforts)
			if info.MeasuredEfforts != nil {
				efforts += "(실측)"
			}
			fmt.Fprintf(out, "%s/%s %d → %d · effort %s · tier %s%s\n", t.Provider, t.Model, old, info.Window, efforts, featureList(info.ServiceTiers), note)
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("설정에 해당 모델이 없습니다: %s", filter)
	}
	return errors.Join(failures...)
}

func (roles Roles) refreshedModel(t config.Target, catalog modelRefresh) (codex.Model, string, error) {
	info := catalog.after[t.Model]
	if catalog.err != nil {
		return info, "", catalog.err
	}
	note := ""
	if catalog.lookupErr != nil {
		if errors.Is(catalog.lookupErr, ErrNoAccount) {
			// The last logout deletes the catalog. CLI can still report the configured window.
			for _, target := range roles.targets {
				if t.Provider == target.Provider && t.Model == target.Model && target.ContextWindow > 0 {
					info.Window, info.Configured = target.ContextWindow, true
					break
				}
			}
		}
		if !info.Configured {
			return info, "", catalog.lookupErr
		}
		note = " · 목록 조회 실패: " + strings.Join(strings.Fields(catalog.lookupErr.Error()), " ") + " · 지정값 사용"
	}
	info, err := usableModel(t.Provider, t.Model, info)
	if err == nil {
		err = roles.checkModel(t.Provider, t.Model, info)
	}
	return info, note, err
}

func (roles Roles) checkModel(provider, model string, info codex.Model) error {
	for r, t := range roles.targets {
		if t.Provider == provider && t.Model == model {
			if err := checkModel(t, r.name, info); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkModel(t config.Target, role string, info codex.Model) error {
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
	return &Role{name: r.name, targets: r.targets[i : i+1], accounts: r.accounts}
}
