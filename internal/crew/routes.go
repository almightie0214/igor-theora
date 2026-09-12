package crew

import (
	"cmp"
	"fmt"
	"slices"
)

// RoleRoutePreference selects a model and capabilities. Studio chooses from
// global login accounts at invocation time; roles never bind accounts.
type RoleRoutePreference struct {
	Role                 RoleID
	Provider             string
	Model                string
	Protocol             string `json:",omitempty"`
	Effort               string `json:",omitempty"`
	Tier                 string `json:",omitempty"`
	RequiredCapabilities []Capability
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
	if err := validateObservedRoute(r); err != nil {
		return err
	}
	for _, field := range []struct{ kind, value string }{
		{"provider", r.Provider}, {"model", r.Model},
	} {
		if err := addIdentity(map[string]struct{}{}, field.value, struct{}{}, field.kind); err != nil {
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
	}
	slices.SortFunc(routes, func(a, b RoleRoutePreference) int { return cmp.Compare(a.Role, b.Role) })
	return routes
}

func validateObservedRoute(r RoleRoutePreference) error {
	for _, value := range []string{r.Protocol, r.Effort} {
		if err := addIdentity(map[string]struct{}{}, value, struct{}{}, "observed route"); err != nil {
			return err
		}
	}
	return nil
}
