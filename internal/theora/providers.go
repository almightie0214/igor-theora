package theora

import (
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

func (a *consoleAPI) providerSettings(*http.Request) (any, error) {
	return config.ReadProviders(a.home)
}

func (a *consoleAPI) saveProviders(r *http.Request) (any, error) {
	var body config.ProviderSettings
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	return body, a.changeProviders(func(all *config.ProviderSettings) error {
		*all = body
		return nil
	})
}

func (a *consoleAPI) changeProviders(change func(*config.ProviderSettings) error) error {
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	all, err := config.ReadProviders(a.home)
	if err == nil {
		err = change(&all)
	}
	if err != nil {
		return err
	}
	if err := all.Validate(); err != nil {
		return &apiError{400, err}
	}
	if err := a.checkProviderRemoval(all); err != nil {
		return err
	}
	if err := config.SaveProviders(a.home, all); err != nil {
		return err
	}
	defer a.settingsChanged()
	if err := a.loadConversationRoles(); err != nil {
		return lang.Errorf("제공자를 저장했지만 다시 적용하지 못했습니다: %w", err)
	}
	return nil
}

func (a *consoleAPI) checkProviderRemoval(body config.ProviderSettings) error {
	prior, err := config.ReadProviders(a.home)
	if err != nil {
		return err
	}
	roles, err := configuredRoles(a.home)
	if err != nil {
		return err
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return err
	}
	accounts, _, err := registry.Accounts(dir)
	if err != nil {
		return err
	}
	for _, old := range prior.Custom {
		if slices.ContainsFunc(body.Custom, func(p config.CustomProvider) bool { return reflect.DeepEqual(p, old) }) {
			continue
		}
		for _, targets := range roles.All() {
			if slices.ContainsFunc(targets, func(t config.Target) bool { return t.Provider == old.ID }) {
				return &apiError{400, lang.Errorf("%s: 먼저 역할에서 이 제공자를 빼세요", old.ID)}
			}
		}
		for _, account := range accounts {
			if account.Provider == old.ID && !strings.HasPrefix(old.ID, "acp:") {
				return &apiError{400, lang.Errorf("%s: 변경하거나 삭제하려면 먼저 이 제공자의 계정을 제거하세요", old.ID)}
			}
		}
	}
	return nil
}
