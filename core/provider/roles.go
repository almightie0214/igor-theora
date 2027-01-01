// Package provider binds ordered role targets to the API accounts in the user profile.
package provider

import (
	"cmp"
	"context"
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
	"github.com/almightie0214/igor-theora/core/lang"
)

type Role struct {
	name     string
	targets  []config.Target
	accounts *accounts
}

type Roles struct {
	Orchestrator, Implementer, Reviewer, Reader *Role
	assistant, judge                            *Role
	pool                                        *accounts
	auto                                        Auto
	autoAssistant                               bool  // Theora chose who takes a conversation over, not the person
	Unread                                      error // why theora.json gives no roles; the models of conversations still answer
}

// Chat binds the model a conversation chose.
func (roles Roles) Chat(t config.ChatTarget) (*Role, error) {
	p, ok := roles.pool.providers.Find(t.Provider)
	if !ok && roles.Unread != nil {
		return nil, roles.Unread
	}
	if !ok || p.EndpointKey() != t.Endpoint {
		return nil, lang.Errorf("%s 제공자가 사라졌거나 주소 또는 규격이 바뀌었습니다. 대화 모델을 다시 고르세요", t.Provider)
	}
	role := roles.Target("assistant", t.Target)
	if roles.assistant != nil {
		others := slices.Clone(roles.assistant.targets)
		if roles.autoAssistant { // What was said goes to no other company before the best model of its own.
			slices.SortStableFunc(others, func(a, b config.Target) int {
				return cmp.Compare(roles.foreign(a, p), roles.foreign(b, p))
			})
		}
		for _, next := range others {
			if next.Provider != t.Provider || next.Model != t.Model {
				role.targets = append(role.targets, next)
			}
		}
	}
	return role, nil
}

// foreign is 1 for a model of another company than that of p.
func (roles Roles) foreign(t config.Target, p codex.Provider) int {
	if own, _ := roles.pool.providers.Find(t.Provider); own.Group() == p.Group() {
		return 0
	}
	return 1
}

func (roles Roles) Target(name string, t config.Target) *Role {
	return &Role{name: name, targets: []config.Target{t}, accounts: roles.pool}
}

func (pool *accounts) report(err error) {
	if pool.progress != nil {
		fmt.Fprintln(pool.progress, err.Error())
	}
}

func Load(home, profile string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
	if states == nil {
		return Roles{}, fmt.Errorf("provider account state store is required")
	}
	var configured config.Roles
	registry, unread := Providers(home)
	if unread != nil {
		registry = slices.Clone(codex.Providers)
	} else if configured, unread = registry.readCheckedRoles(home); errors.Is(unread, os.ErrNotExist) {
		unread = nil
	}
	if unread != nil {
		configured = config.Roles{}
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
	}
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return Roles{}, err
	}
	signedIn, _, err := registry.Accounts(dir)
	if err != nil {
		return Roles{}, err
	}
	var providers []string
	for _, a := range signedIn {
		providers = append(providers, a.Provider)
	}
	var auto Auto
	autoAssistant := len(configured.Assistant) == 0
	if unread == nil {
		if err := states.ApplyModelWindows(context.Background(), registry, providers); err != nil {
			return Roles{}, err
		}
		if auto, err = registry.Auto(context.Background(), home, dir, states); err != nil {
			return Roles{}, err
		}
		configured = auto.Fill(configured)
	}
	pool := &accounts{providers: registry, dir: dir, http: client, files: make(map[string]*account), states: states, progress: progress, home: home}
	bind := func(name string, targets []config.Target) *Role {
		if len(targets) == 0 {
			return nil
		}
		return &Role{name: name, targets: targets, accounts: pool}
	}
	return Roles{
		Orchestrator: bind("orchestrator", configured.Orchestrator), Implementer: bind("implementer", configured.Implementer),
		Reviewer: bind("reviewer", configured.Reviewer), Reader: bind("reader", configured.Reader),
		assistant: bind("assistant", configured.Assistant), judge: bind("judge", configured.Judge), pool: pool, auto: auto, autoAssistant: autoAssistant, Unread: unread,
	}, nil
}

// LoadWork is Load for a command. The console reads the lists of models, which a person who signed in from the terminal may
// never have opened, so while a role of a Task has no model this reads the list of each account that has none.
func LoadWork(ctx context.Context, home, profile string, progress io.Writer, client *http.Client, states StateStore) (Roles, error) {
	roles, err := Load(home, profile, progress, client, states)
	if err != nil || roles.Unread != nil || roles.Orchestrator != nil && roles.Implementer != nil && roles.Reviewer != nil {
		return roles, err
	}
	pool, asked := roles.pool, map[string]bool{}
	signedIn, _, err := pool.providers.Accounts(pool.dir)
	if err != nil {
		return Roles{}, err
	}
	for _, a := range signedIn {
		p, ok := pool.providers.Find(a.Provider)
		if !ok || p.JudgeOnly || asked[p.ID] {
			continue
		}
		asked[p.ID] = true
		known, err := states.LoadModels(ctx, p)
		if err != nil {
			return Roles{}, err
		}
		if len(known) > 0 {
			continue
		}
		problem, err := pool.refreshCatalog(ctx, p, "", false)
		if err != nil {
			return Roles{}, err
		}
		if problem != nil {
			pool.report(problem)
		}
	}
	return Load(home, profile, progress, client, states)
}

func ReadCheckedRoles(home string) (config.Roles, error) {
	list, err := Providers(home)
	if err != nil {
		return config.Roles{}, err
	}
	return list.readCheckedRoles(home)
}

func (list Registry) readCheckedRoles(home string) (config.Roles, error) {
	roles, err := config.ReadRoles(home)
	if err != nil {
		return roles, err
	}
	if err := list.CheckRoles(roles); err != nil {
		return roles, fmt.Errorf("%s: %w", filepath.Join(home, "config", "theora.json"), err)
	}
	return roles, nil
}

func (list Registry) CheckRoles(roles config.Roles) error {
	windows := map[[2]string]int{}
	for name, targets := range roles.All() {
		seen := map[[2]string]bool{}
		for i, t := range targets {
			key := [2]string{t.Provider, t.Model}
			problem := list.targetProblem(name, t, seen[key], windows[key])
			if problem != nil {
				return &SettingError{name, lang.Errorf("%d번째 대상: %w", i+1, problem)}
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
func (list Registry) targetProblem(role string, t config.Target, duplicate bool, window int) error {
	p, known := list.Find(t.Provider)
	switch {
	case !validThresholds(role, t.Thresholds):
		return lang.Errorf("thresholds는 판정 대상에 0에서 1 사이로 설정해야 합니다")
	case !known:
		return lang.Errorf("알 수 없는 provider %q", t.Provider)
	case role == "judge" && p.Transport() == "cli":
		return lang.Errorf("판정 역할에는 직접 API만 사용할 수 있습니다")
	case p.JudgeOnly && role != "judge":
		return lang.Errorf("%s은 판정 역할에서만 사용할 수 있습니다", p.Name)
	case strings.TrimSpace(t.Model) == "":
		return lang.Errorf("model이 필요합니다")
	case t.ServiceTier != "" && !p.SupportsServiceTier():
		return lang.Errorf("service_tier는 openai, codex, codex-cli만 설정할 수 있습니다")
	case duplicate:
		return lang.Errorf("중복 대상 %s/%s", t.Provider, t.Model)
	case t.ContextWindow < 0:
		return lang.Errorf("context_window는 0보다 커야 합니다")
	case t.ContextWindow > 0 && window > 0 && window != t.ContextWindow:
		return lang.Errorf("%s/%s의 context_window가 다른 역할(%d)과 다릅니다", t.Provider, t.Model, window)
	}
	return nil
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
	for _, r := range []*Role{roles.Implementer, roles.Reviewer, roles.Orchestrator, roles.Reader, roles.assistant, roles.judge} {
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
		var line string
		if err != nil {
			line = lang.Say("%s/%s %d → 실패: %w", t.Provider, t.Model, old, err)
			failures = append(failures, err)
		} else {
			efforts := featureList(info.Efforts).Error()
			if info.MeasuredEfforts != nil {
				efforts = lang.Say("%w(실측)", efforts)
			}
			line = lang.Say("%s/%s %d → %d · effort %w · tier %w", t.Provider, t.Model, old, info.Window, efforts, featureList(info.ServiceTiers))
		}
		if note != "" {
			line = lang.Say("%w · %w", line, note)
		}
		fmt.Fprintln(out, strings.Join(strings.Fields(line), " "))
	}
	if len(seen) == 0 {
		return lang.Errorf("설정에 해당 모델이 없습니다: %s", filter)
	}
	return errors.Join(failures...)
}

func (roles Roles) refreshedModel(t config.Target, catalog modelRefresh) (codex.Model, string, error) {
	info := catalog.after[t.Model]
	if catalog.err != nil {
		return info, "", catalog.err
	}
	var note string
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
		note = lang.Say("목록 조회 실패: %w · 지정값 사용", catalog.lookupErr)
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
	if problem := settingProblem(t, info); problem != nil {
		return &codex.ErrTargetSetting{Role: role, Target: t.Provider + "/" + t.Model, Reason: problem}
	}
	return nil
}

// settingProblem is the one rule for a target's effort and service tier, for saving, the
// settings screen and calling.
//   - effort: a listed set takes its values, an empty list only no effort, and a model whose
//     list says nothing (nil, including a model the list lacks) a written effort. A model
//     whose list says nothing but was measured reads the measurement as its list, except
//     that a level the measurement could not decide stays unknown and passes. Judge-only
//     providers take none. Compatible servers with unknown levels can omit effort.
//   - service tier: a listed set takes its values; an unknown list, empty and "default" pass.
//
// The reason leaves out the target, which every place that shows it already names.
func settingProblem(t config.Target, info codex.Model) error {
	if problem := effortProblem(t, info); problem != nil {
		return problem
	}
	if tiers := info.ServiceTiers; t.ServiceTier != "" && t.ServiceTier != "default" && tiers != nil && !slices.Contains(tiers, t.ServiceTier) {
		return lang.Errorf("service_tier %q를 지원하지 않습니다(지원: %w)", t.ServiceTier, featureList(tiers))
	}
	return nil
}

// effortProblem is the effort half of settingProblem.
func effortProblem(t config.Target, info codex.Model) error {
	efforts := info.Efforts
	p, _ := codex.ProviderByID(t.Provider)
	switch {
	case p.JudgeOnly:
	case codex.IsCLI(t.Provider) && t.Effort == "":
	case efforts == nil && t.Effort == "" && strings.HasPrefix(t.Provider, "custom:"):
	case info.MeasuredEfforts != nil && t.Effort != "" && !slices.ContainsFunc(info.MeasuredEfforts, func(m codex.MeasuredEffort) bool { return m.Effort == t.Effort }):
		// A level the measurement could not decide is unknown, and an unknown level passes.
	case efforts == nil && strings.TrimSpace(t.Effort) == "":
		return lang.Errorf("목록이 effort를 알려 주지 않아 effort를 적어야 합니다")
	case unsupportedEffort(efforts, t.Effort):
		return lang.Errorf("effort %q를 지원하지 않습니다(지원: %w)", t.Effort, featureList(efforts))
	}
	return nil
}

func unsupportedEffort(levels []string, effort string) bool {
	if len(levels) == 0 {
		return levels != nil && effort != ""
	}
	return !slices.Contains(levels, effort)
}

// SettingError identifies the role that needs correction.
type SettingError struct {
	Role    string
	Problem error
}

var roleNames = map[string]error{"assistant": lang.Errorf("대화 도우미"), "orchestrator": lang.Errorf("조율자"), "implementer": lang.Errorf("구현자"),
	"reviewer": lang.Errorf("리뷰어"), "reader": lang.Errorf("읽기"), "judge": lang.Errorf("판정")}

func (e *SettingError) Error() string { return e.Unwrap().Error() }
func (e *SettingError) Unwrap() error { return lang.Errorf("%w · %w", roleNames[e.Role], e.Problem) }

// TargetProblem is a target the setting rule turns away; calls skip it to the role's next target.
type TargetProblem struct {
	Role    string
	Target  config.Target
	Index   int
	Problem error
}

// SettingProblems applies the setting rule to every target with the stored model lists.
func (registry Registry) SettingProblems(ctx context.Context, roles config.Roles, states StateStore) ([]TargetProblem, error) {
	lists := map[string]map[string]codex.Model{}
	var problems []TargetProblem
	for name, targets := range roles.All() {
		for i, t := range targets {
			models, ok := lists[t.Provider]
			if !ok {
				var err error
				p, _ := registry.Find(t.Provider)
				if models, err = states.LoadModels(ctx, p); err != nil {
					return nil, err
				}
				lists[t.Provider] = models
			}
			if problem := settingProblem(t, models[t.Model]); problem != nil {
				problems = append(problems, TargetProblem{name, t, i, problem})
			}
		}
	}
	return problems, nil
}

// CheckNewSettings refuses roles a person is saving when a target the save adds or changes
// breaks the setting rule. A target the settings already hold with the same effort and
// service tier passes: the role row shows why and calls skip it, so it cannot block fixing another.
func (registry Registry) CheckNewSettings(ctx context.Context, roles, saved config.Roles, states StateStore) error {
	key := func(role string, t config.Target) [5]string {
		return [5]string{role, t.Provider, t.Model, t.Effort, t.ServiceTier}
	}
	held := map[[5]string]bool{}
	for name, targets := range saved.All() {
		for _, t := range targets {
			held[key(name, t)] = true
		}
	}
	problems, err := registry.SettingProblems(ctx, roles, states)
	if err != nil {
		return err
	}
	for _, p := range problems {
		if !held[key(p.Role, p.Target)] {
			return &SettingError{p.Role, lang.Errorf("%d번째 대상 %s/%s: %w", p.Index+1, p.Target.Provider, p.Target.Model, p.Problem)}
		}
	}
	return nil
}

func featureList(values []string) error {
	switch named := slices.DeleteFunc(slices.Clone(values), func(v string) bool { return v == "" }); {
	case values == nil:
		return lang.Errorf("모름")
	case len(values) == 0:
		return lang.Errorf("없음")
	case len(named) == 0:
		return lang.Errorf("기본")
	case len(named) < len(values):
		return lang.Errorf("기본, %s", strings.Join(named, ", "))
	default:
		return lang.Errorf("%s", strings.Join(named, ", "))
	}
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
