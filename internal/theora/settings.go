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
	lists := map[string]any{"alone": roles.Alone}
	for name, list := range roles.All() {
		if list == nil {
			list = []config.Target{}
		}
		lists[name] = list
	}
	accounts, err := consoleAccounts(r.Context(), a.home, a.profile, a.db)
	if err != nil {
		return nil, err
	}
	var providers []string
	for _, p := range accounts.Providers {
		providers = append(providers, p.ID)
	}
	problems := map[string]string{}
	for _, account := range accounts.Accounts {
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
	targetProblems, err := a.skippedTargets(r.Context(), roles)
	if err != nil {
		return nil, err
	}
	filled, err := a.openRoles(r.Context(), roles)
	if err != nil {
		return nil, err
	}
	return map[string]any{"roles": lists, "auto": filled, "providers": providers, "judge_problems": a.judgeProblems.Targets(roles.Judge, problems), "target_problems": targetProblems}, nil
}

// openRoles has what the roles that the person left open use now. Who judges depends on the model at work, so it is not here.
func (a *consoleAPI) openRoles(ctx context.Context, roles config.Roles) (map[string][]config.Target, error) {
	auto, err := a.auto(ctx)
	if err != nil {
		return nil, err
	}
	open, filled := map[string]bool{}, map[string][]config.Target{}
	for name, list := range roles.All() {
		open[name] = len(list) == 0
	}
	for name, list := range auto.Fill(roles).All() {
		if open[name] && len(list) > 0 {
			filled[name] = list
		}
	}
	return filled, nil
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

func (a *consoleAPI) saveRoles(r *http.Request) (any, error) {
	var body struct {
		Roles config.Roles `json:"roles"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	return body, a.changeRoles(r.Context(), func(roles *config.Roles) error {
		*roles = body.Roles
		return nil
	})
}

func (a *consoleAPI) changeRoles(ctx context.Context, change func(*config.Roles) error) error {
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	saved, err := configuredRoles(a.home)
	if err != nil {
		return err
	}
	roles := saved
	if err := change(&roles); err != nil {
		return err
	}
	roles.Alone = roles.Alone && len(roles.Assistant) == 0
	registry, err := provider.Providers(a.home)
	if err != nil {
		return err
	}
	if err := registry.CheckRoles(roles); err != nil {
		return err
	}
	if err := registry.CheckNewSettings(ctx, roles, saved, a.db); err != nil {
		return err
	}
	if err := config.SaveRoles(a.home, roles); err != nil {
		return err
	}
	defer a.settingsChanged()
	if err := a.loadConversationRoles(); err != nil {
		return lang.Errorf("역할 설정을 저장했지만 다시 적용하지 못했습니다: %w", err)
	}
	return nil
}
