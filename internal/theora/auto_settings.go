package theora

import (
	"context"
	"net/http"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

// auto is what Theora picks by itself of the accounts that there are now.
func (a *consoleAPI) auto(ctx context.Context) (provider.Auto, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	return registry.Auto(ctx, a.home, dir, a.db)
}

// autoCompany is a company in the order that it is tried, with the model that fills the roles left open.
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
	return okResult(a.changeAuto(r.Context(), func(saved *config.Auto) error {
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

func (a *consoleAPI) changeAuto(_ context.Context, change func(*config.Auto) error) error {
	if err := config.ChangeAuto(a.home, change); err != nil {
		return err
	}
	return a.accountsChanged()
}
