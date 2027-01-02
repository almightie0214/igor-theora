package theora

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

func configuredRoles(home string) (config.Roles, error) {
	if err := config.Upgrade(home); err != nil {
		return config.Roles{}, err
	}
	roles, err := config.ReadRoles(home)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return roles, err
}

func (a *consoleAPI) roleSettings(r *http.Request) (any, error) {
	roles, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	auto, err := config.ReadAuto(a.home)
	if err != nil {
		return nil, err
	}
	accounts, err := consoleAccounts(r.Context(), a.home, a.profile, a.db)
	if err != nil {
		return nil, err
	}
	var providers []string
	for _, p := range accounts.Providers {
		providers = append(providers, p.ID)
	}
	targetProblems, err := a.skippedTargets(r.Context(), roles)
	if err != nil {
		return nil, err
	}
	registry, dir, err := a.keyring()
	if err != nil {
		return nil, err
	}
	newer, err := registry.Newer(r.Context(), a.home, dir, a.db, roles)
	if err != nil {
		return nil, err
	}
	lists, written := map[string][]config.Target{}, []string{}
	for name, list := range roles.All() {
		if auto.Wrote(name, list) {
			written = append(written, name)
		}
		if list == nil {
			list = []config.Target{}
		}
		lists[name] = list
	}
	answer := map[string]any{"roles": lists, "auto": written, "newer": newer, "providers": providers, "judge_problems": a.judgeProblems.Targets(roles.Judge, judgeAccounts(accounts.Accounts)), "target_problems": targetProblems}
	if why := a.whyUnsettled(); why != nil {
		answer["unsettled"] = why.Error()
	}
	return answer, nil
}

// judgeAccounts tells of each provider that only judges why none of its accounts can, and is empty for one that has one.
func judgeAccounts(accounts []consoleAccount) map[string]string {
	problems := map[string]string{}
	for _, account := range accounts {
		p, _ := codex.ProviderByID(account.Provider)
		if !p.JudgeOnly {
			continue
		}
		if existing, seen := problems[p.ID]; seen && existing == "" {
			continue
		}
		switch {
		case account.AuthError != "":
			problems[p.ID] = account.AuthError
		case !account.LoggedIn:
			problems[p.ID] = lang.Say("키 없음")
		case account.Rejection != nil:
			problems[p.ID] = account.Rejection.Reason
		default:
			problems[p.ID] = ""
		}
	}
	return problems
}

// skippedTargets names, per role and provider/model, the targets a settings file gives an
// effort or service tier their model's list refuses; each call skips them, and the role row says why.
func (a *consoleAPI) skippedTargets(ctx context.Context, roles config.Roles) (map[string]map[string]string, error) {
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	problems, err := registry.SettingProblems(ctx, roles, a.db)
	if err != nil {
		return nil, err
	}
	skipped := map[string]map[string]string{}
	for _, p := range problems {
		if skipped[p.Role] == nil {
			skipped[p.Role] = map[string]string{}
		}
		skipped[p.Role][p.Target.Provider+"/"+p.Target.Model] = p.Problem.Error()
	}
	return skipped, nil
}

// saveRoles takes the lists that the person changed. One that is null is left to Theora, which writes it anew.
func (a *consoleAPI) saveRoles(r *http.Request) (any, error) {
	var body struct {
		Roles map[string][]config.Target `json:"roles"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.changeRoles(r.Context(), func(roles *config.Roles) error {
		for name, targets := range body.Roles {
			list := roles.List(name)
			if list == nil {
				return &apiError{400, lang.Errorf("없는 역할: %s", name)}
			}
			*list = targets
		}
		return nil
	}))
}

func (a *consoleAPI) changeRoles(ctx context.Context, change func(*config.Roles) error) error {
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	registry, err := provider.Providers(a.home)
	if err != nil {
		return err
	}
	if err := config.ChangeModels(a.home, func(roles *config.Roles, _ *config.Auto) error {
		saved := *roles
		if err := change(roles); err != nil {
			return err
		}
		if err := registry.CheckRoles(*roles); err != nil {
			return err
		}
		return registry.CheckNewSettings(ctx, *roles, saved, a.db)
	}); err != nil {
		return err
	}
	if err := a.accountsChanged(); err != nil {
		return lang.Errorf("역할 설정을 저장했지만 다시 적용하지 못했습니다: %w", err)
	}
	return nil
}

// renewModel puts the later version of a model in every list that has it.
func (a *consoleAPI) renewModel(r *http.Request) (any, error) {
	var model config.ModelName
	if err := decode(r, &model, 1024); err != nil {
		return nil, err
	}
	registry, dir, err := a.keyring()
	if err != nil {
		return nil, err
	}
	if err := registry.Renew(r.Context(), a.home, dir, a.db, model); err != nil {
		return nil, err
	}
	return okResult(a.accountsChanged())
}
