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
		if err := h.checkConnectedAccounts(ctx, &issues); err != nil {
			return nil, err
		}
		if len(issues) > 0 {
			result.Issues = issues
			return result, nil
		}
		result.RoleRouteValidation, err = runtime.ValidateRoleRoute(ctx, check)
		return result, err
	})}
}

func (h *LocalAPI) roleRouteCheck(config crew.ConfigRevision, r crew.RoleRoutePreference) (studio.RoleRouteCheck, []studio.RoleRouteIssue) {
	check := studio.RoleRouteCheck{Provider: r.Provider, Model: r.Model, Protocol: r.Protocol, Effort: r.Effort, Tier: r.Tier, Policy: studio.RolePolicyReference{ID: r.Policy.ID, Revision: r.Policy.Revision}, Accounts: map[studio.AccountID]string{}}
	allowed := slices.Clone(h.config.RoleAccounts)
	// Crew's already approved Project routes authorize only this explicit subset,
	// never the global registry. New accounts require trusted host authorization.
	for _, route := range config.Routes {
		for _, id := range roleAccounts(route) {
			allowed = append(allowed, studio.AccountID(id))
		}
	}
	var issues []studio.RoleRouteIssue
	for _, id := range roleAccounts(r) {
		account := studio.AccountID(id)
		if !slices.Contains(allowed, account) {
			issues = append(issues, studio.RoleRouteIssue{Account: account, Code: "account_not_allowed"})
		}
		check.Accounts[account] = r.CatalogRevisions[id]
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

// Check the immutable CAS base, not latest state: later route removal must not
// break an exact command replay. Crew still arbitrates replay and stale writes.
func (h *LocalAPI) authorizeCrewAccounts(ctx context.Context, owner crew.Root, c crew.PublishCommand) error {
	var base crew.ConfigRevision
	if c.ExpectedRevision != 0 {
		var err error
		base, err = owner.Query(ctx, c.Project, c.ExpectedRevision)
		if err != nil {
			return err
		}
	}
	for _, route := range c.Routes {
		_, issues := h.roleRouteCheck(base, route)
		if err := h.checkConnectedAccounts(ctx, &issues); err != nil {
			return err
		}
		if len(issues) > 0 {
			return studio.ErrPolicyAuthority
		}
	}
	return nil
}

func (h *LocalAPI) checkConnectedAccounts(ctx context.Context, issues *[]studio.RoleRouteIssue) error {
	if len(*issues) == 0 {
		return nil
	}
	accounts, err := h.accountAuthority.ConnectedAccounts(ctx, crew.ProjectKey(h.config.Project))
	if err != nil {
		return err
	}
	*issues = slices.DeleteFunc(*issues, func(issue studio.RoleRouteIssue) bool {
		return issue.Code == "account_not_allowed" && slices.Contains(accounts, crew.AccountID(issue.Account))
	})
	return nil
}

func roleAccounts(r crew.RoleRoutePreference) []crew.AccountID {
	if r.FixedAccount != "" {
		return []crew.AccountID{r.FixedAccount}
	}
	return r.ApprovedPool
}
