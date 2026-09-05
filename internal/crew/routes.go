package crew

import (
	"cmp"
	"fmt"
	"slices"
)

// AccountID is an opaque Studio registry reference, never a credential.
type AccountID string

// RoutePolicyReference pins Studio policy configuration, not selection state.
type RoutePolicyReference struct {
	ID       string
	Revision string
}

// RoleRoutePreference constrains future admission in its ConfigRevision.Project.
// Exactly one of ApprovedPool (an explicit approved subset) or FixedAccount is
// required. Capability requirements add to Role/Profile requirements, not replace
// them. Studio must validate catalog access and current revocation at dispatch;
// saving these references does not assert availability or authorize fallback.
type RoleRoutePreference struct {
	Role                 RoleID
	Provider             string
	Model                string
	RequiredCapabilities []Capability
	ApprovedPool         []AccountID `json:",omitempty"`
	FixedAccount         AccountID   `json:",omitempty"`
	Policy               RoutePolicyReference
}

// ValidateRoutePreferences validates local shape and references without I/O.
// Missing Role preferences are allowed for incomplete configuration; consumers
// must not infer a default route. Policy/account existence belongs to Studio.
func ValidateRoutePreferences(routes []RoleRoutePreference, registry Registry) error {
	if err := ValidateRegistry(registry); err != nil {
		return err
	}
	roles := make(map[RoleID]struct{}, len(registry.Roles))
	for _, role := range registry.Roles {
		roles[role.ID] = struct{}{}
	}
	seen := make(map[RoleID]struct{}, len(routes))
	for _, route := range routes {
		if err := addIdentity(seen, route.Role, struct{}{}, "route role"); err != nil {
			return err
		}
		if _, ok := roles[route.Role]; !ok {
			return fmt.Errorf("route: unknown role %q", route.Role)
		}
		if err := validateRoute(route); err != nil {
			return fmt.Errorf("route role %q: %w", route.Role, err)
		}
	}
	return nil
}

func validateRoute(r RoleRoutePreference) error {
	for _, field := range []struct{ kind, value string }{
		{"provider", r.Provider}, {"model", r.Model},
		{"route policy", r.Policy.ID}, {"route policy revision", r.Policy.Revision},
	} {
		if err := addIdentity(map[string]struct{}{}, field.value, struct{}{}, field.kind); err != nil {
			return err
		}
	}
	if (len(r.ApprovedPool) > 0) == (r.FixedAccount != "") {
		return fmt.Errorf("require exactly one approved pool or fixed account")
	}
	accounts := make(map[AccountID]struct{})
	for _, account := range r.ApprovedPool {
		if err := addIdentity(accounts, account, struct{}{}, "approved account"); err != nil {
			return err
		}
	}
	if r.FixedAccount != "" {
		if err := addIdentity(accounts, r.FixedAccount, struct{}{}, "fixed account"); err != nil {
			return err
		}
	}
	capabilities := make(map[Capability]struct{})
	for _, capability := range r.RequiredCapabilities {
		if err := addIdentity(capabilities, capability, struct{}{}, "route capability"); err != nil {
			return err
		}
	}
	return nil
}

func canonicalRoutes(routes []RoleRoutePreference) []RoleRoutePreference {
	routes = append([]RoleRoutePreference(nil), routes...)
	for i := range routes {
		routes[i].RequiredCapabilities = canonicalCapabilities(routes[i].RequiredCapabilities)
		routes[i].ApprovedPool = append([]AccountID(nil), routes[i].ApprovedPool...)
		slices.Sort(routes[i].ApprovedPool)
	}
	slices.SortFunc(routes, func(a, b RoleRoutePreference) int { return cmp.Compare(a.Role, b.Role) })
	return routes
}
