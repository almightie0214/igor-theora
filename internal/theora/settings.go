package theora

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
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
	lists := map[string][]config.Target{}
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
			problems[p.ID] = a.language().Say("키 없음")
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
	return map[string]any{"roles": lists, "providers": providers, "judge_problems": a.judgeProblems.Targets(a.language(), roles.Judge, problems), "target_problems": targetProblems}, nil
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
		skipped[p.Role][p.Target.Provider+"/"+p.Target.Model] = a.language().Error(p.Problem)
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
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	if err := registry.CheckRoles(body.Roles); err != nil {
		return nil, err
	}
	saved, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	if err := registry.CheckNewSettings(r.Context(), body.Roles, saved, a.db); err != nil {
		return nil, err
	}
	if err := config.SaveRoles(a.home, body.Roles); err != nil {
		return nil, err
	}
	defer a.settingsChanged()
	if err := a.loadConversationRoles(); err != nil {
		return nil, lang.Errorf("역할 설정을 저장했지만 다시 적용하지 못했습니다: %w", err)
	}
	return body, nil
}

func (a *consoleAPI) usageReport(r *http.Request) (any, error) {
	query := r.URL.Query()
	var since, until time.Time
	for name, at := range map[string]*time.Time{"since": &since, "until": &until} {
		if value := query.Get(name); value != "" {
			var err error
			if *at, err = time.Parse(time.RFC3339, value); err != nil {
				return nil, &apiError{400, lang.Errorf("%s에 RFC3339 시각이 필요합니다", name)}
			}
		}
	}
	report, err := a.db.UsageReport(query.Get("project"), since, until, query.Get("by"))
	if errors.Is(err, store.ErrUsageGroup) {
		return nil, &apiError{400, lang.Errorf("by에 provider·model·account·role·owner·date 중 하나가 필요합니다")}
	}
	return report, err
}
