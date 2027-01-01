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
		return provider.Auto{}, err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return provider.Auto{}, err
	}
	return registry.Auto(ctx, a.home, dir, a.db)
}

// autoCompany is a company in the order that it is tried, with the model that does its work and those it can be.
type autoCompany struct {
	Group  string             `json:"group"`
	Main   *config.ModelName  `json:"main,omitempty"`
	Models []config.ModelName `json:"models"`
}

func (a *consoleAPI) autoSettings(r *http.Request) (any, error) {
	auto, err := a.auto(r.Context())
	if err != nil {
		return nil, err
	}
	roles, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	companies := []autoCompany{}
	for _, c := range auto.Companies {
		row := autoCompany{Group: c.ID, Models: []config.ModelName{}}
		for _, t := range c.Models {
			row.Models = append(row.Models, config.ModelName{Provider: t.Provider, Model: t.Model})
		}
		if c.Main.Model != "" {
			row.Main = &config.ModelName{Provider: c.Main.Provider, Model: c.Main.Model}
		}
		companies = append(companies, row)
	}
	// chosen: the person wrote down who takes a conversation over, so pass decides nothing.
	return map[string]any{"companies": companies, "pass": auto.Pass, "chosen": len(roles.Assistant) > 0}, nil
}

// saveAuto takes one change at a time: the order of the companies, the main model of one, or whether the next takes over.
func (a *consoleAPI) saveAuto(r *http.Request) (any, error) {
	var body struct {
		Order []string          `json:"order"`
		Group string            `json:"group"`
		Main  *config.ModelName `json:"main"`
		Pass  *bool             `json:"pass"`
	}
	if err := decode(r, &body, 64<<10); err != nil {
		return nil, err
	}
	now, err := a.auto(r.Context())
	if err != nil {
		return nil, err
	}
	return okResult(a.changeAuto(r.Context(), func(saved *config.Auto) error {
		if body.Order != nil {
			var companies []string
			for _, c := range now.Companies {
				companies = append(companies, c.ID)
			}
			if !slices.Equal(slices.Sorted(slices.Values(body.Order)), slices.Sorted(slices.Values(companies))) {
				return &apiError{400, lang.Errorf("연결한 회사를 빠짐없이 한 번씩 적어야 합니다")}
			}
			// A company without an account now keeps its place behind them.
			saved.Order = append(body.Order, slices.DeleteFunc(saved.Order, func(group string) bool { return slices.Contains(body.Order, group) })...)
		}
		if body.Main != nil {
			family := ""
			for _, c := range now.Companies {
				for i, t := range c.Models {
					if c.ID == body.Group && t.Provider == body.Main.Provider && t.Model == body.Main.Model {
						family = c.Families[i]
					}
				}
			}
			if family == "" {
				return &apiError{400, lang.Errorf("이 회사에서 고를 수 있는 모델이 아닙니다")}
			}
			if saved.Main == nil {
				saved.Main = map[string]string{}
			}
			saved.Main[body.Group] = family // A later version takes the place of the one chosen.
		}
		if body.Pass != nil {
			saved.Pass = *body.Pass
		}
		return nil
	}))
}

func (a *consoleAPI) changeAuto(_ context.Context, change func(*config.Auto) error) error {
	if err := config.ChangeAuto(a.home, change); err != nil {
		return err
	}
	return a.accountsChanged()
}
