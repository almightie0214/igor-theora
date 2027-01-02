package theora

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

// keyring is where the accounts are: the providers that there are, and the folder that has the keys.
func (a *consoleAPI) keyring() (provider.Registry, string, error) {
	dir, err1 := config.SecretsDir(a.profile)
	registry, err2 := provider.Providers(a.home)
	return registry, dir, cmp.Or(err1, err2)
}

// auto is what Theora picks of the accounts that there are now.
func (a *consoleAPI) auto(ctx context.Context) (provider.Auto, error) {
	registry, dir, err := a.keyring()
	if err != nil {
		return nil, err
	}
	return registry.Auto(ctx, a.home, dir, a.db)
}

// bindRoles writes the lists that Theora settles by itself, and has the conversations use the models that the lists have now. Only
// one at a time does, so the last one goes by every account and every list of models that there is.
func (a *consoleAPI) bindRoles() error {
	a.bindMu.Lock()
	defer a.bindMu.Unlock()
	registry, dir, unread := a.keyring()
	var settled error
	if unread == nil { // What is wrong with the providers is told by loading the roles.
		settled = registry.Settle(a.ctx, a.home, dir, a.db)
	}
	if settled != nil {
		settled = lang.Errorf("자동 설정을 저장하지 못했습니다: %w", settled)
	}
	a.unsettled.Store(&settled)
	return cmp.Or(a.loadConversationRoles(), settled)
}

// whyUnsettled is why the lists that Theora writes could not be saved when the roles were last bound.
func (a *consoleAPI) whyUnsettled() error {
	if why := a.unsettled.Load(); why != nil {
		return *why
	}
	return nil
}

// autoCompany is a company in the order that it is tried, with its main model of now.
type autoCompany struct {
	Group string            `json:"group"`
	Main  *config.ModelName `json:"main,omitempty"`
}

func (a *consoleAPI) autoSettings(r *http.Request) (any, error) {
	auto, err := a.auto(r.Context())
	if err != nil {
		return nil, err
	}
	companies := []autoCompany{}
	for _, c := range auto {
		row := autoCompany{Group: c.ID}
		if c.Main.Model != "" {
			row.Main = &config.ModelName{Provider: c.Main.Provider, Model: c.Main.Model}
		}
		companies = append(companies, row)
	}
	return map[string]any{"companies": companies}, nil
}

// saveAuto takes the order of the companies.
func (a *consoleAPI) saveAuto(r *http.Request) (any, error) {
	var body struct {
		Order []string `json:"order"`
	}
	if err := decode(r, &body, 64<<10); err != nil {
		return nil, err
	}
	now, err := a.auto(r.Context())
	if err != nil {
		return nil, err
	}
	return okResult(a.changeAuto(r.Context(), func(saved *config.Companies) error {
		var companies []string
		for _, c := range now {
			companies = append(companies, c.ID)
		}
		if !slices.Equal(slices.Sorted(slices.Values(body.Order)), slices.Sorted(slices.Values(companies))) {
			return &apiError{400, lang.Errorf("연결한 회사를 빠짐없이 한 번씩 적어야 합니다")}
		}
		// A company without an account now keeps its place behind them.
		saved.Order = append(body.Order, slices.DeleteFunc(saved.Order, func(group string) bool { return slices.Contains(body.Order, group) })...)
		return nil
	}))
}

// changeAuto is for the order of the companies what changeRoles is for the roles.
func (a *consoleAPI) changeAuto(_ context.Context, change func(*config.Companies) error) error {
	if err := config.ChangeModels(a.home, func(_ *config.Roles, auto *config.Auto) error { return change(&auto.Companies) }); err != nil {
		return err
	}
	return a.accountsChanged()
}
