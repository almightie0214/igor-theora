package bridge

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localRoleValidation struct {
	Project  flow.ProjectKey
	Revision uint64
	Route    crew.RoleRoutePreference
}
type localRoleValidationResult struct {
	Project  flow.ProjectKey
	Revision uint64
	Route    crew.RoleRoutePreference
	studio.RoleRouteValidation
}

func (h *LocalAPI) roleSettingsRoutes(owner crew.Root, runtime *studio.Store) {
	h.routes["/api/studio/role/accounts"] = localRoute{execute: localCommand(func(ctx context.Context, _ localQuery) (any, error) {
		return h.roleAccountChoices(ctx, owner, runtime)
	})}
	h.routes["/api/crew/current"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryCurrent(ctx, crew.ProjectKey(c.Project))
	})}
	h.routes["/api/studio/role/validate"] = localRoute{execute: localCommand(func(ctx context.Context, c localRoleValidation) (any, error) {
		config, err := owner.QueryCurrent(ctx, crew.ProjectKey(c.Project))
		if err != nil {
			return nil, err
		}
		if config.Revision != c.Revision {
			return nil, crew.ErrRevisionConflict
		}
		result := localRoleValidationResult{Project: c.Project, Revision: c.Revision, Route: c.Route}
		if err := crew.ValidateRoutePreferences([]crew.RoleRoutePreference{c.Route}, config.Registry); err != nil {
			result.Issues = []studio.RoleRouteIssue{{Code: "invalid_role_route"}}
			return result, nil
		}
		check, issues := h.roleRouteCheck(config, c.Route)
		if len(issues) > 0 {
			result.Issues = issues
			return result, nil
		}
		result.RoleRouteValidation, err = runtime.ValidateRoleRoute(ctx, check)
		return result, err
	})}
}

func (h *LocalAPI) roleRouteCheck(config crew.ConfigRevision, r crew.RoleRoutePreference) (studio.RoleRouteCheck, []studio.RoleRouteIssue) {
	check := studio.RoleRouteCheck{Provider: r.Provider, Model: r.Model, Protocol: r.Protocol, Effort: r.Effort, Tier: r.Tier, Accounts: map[studio.AccountID]string{}}
	var issues []studio.RoleRouteIssue
	for _, id := range roleAccounts(r) {
		check.Accounts[studio.AccountID(id)] = r.CatalogRevisions[id]
	}
	requirements := slices.Clone(r.RequiredCapabilities)
	for _, role := range config.Registry.Roles {
		if role.ID == r.Role {
			requirements = append(requirements, role.RequiredCapabilities...)
		}
	}
	for _, profile := range config.Registry.Profiles {
		if profile.Role == r.Role {
			requirements = append(requirements, profile.RequiredCapabilities...)
		}
	}
	slices.Sort(requirements)
	for _, capability := range slices.Compact(requirements) {
		check.Required = append(check.Required, studio.Capability(capability))
	}
	return check, issues
}

func roleAccounts(r crew.RoleRoutePreference) []crew.AccountID {
	if r.FixedAccount != "" {
		return []crew.AccountID{r.FixedAccount}
	}
	return r.ApprovedPool
}
