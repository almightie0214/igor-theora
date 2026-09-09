//go:build theora_fixture && windows

package bridge

import (
	"context"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRoleSettingsOverlappingRequirementsCatalog(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: newProductionWireFixture(t)})
	account, observed := fixtureOperatorAccount(t, rt, "one", 1)
	ctx := context.Background()
	_, err := rt.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "operator", Administrator: true}, studio.RotationCommand{Command: "policy", Provider: "openai", Mode: studio.RotationContinuity})
	if err != nil {
		t.Fatal(err)
	}
	c := crewRuntimeFixture(t)
	for i := range c.Registry.Roles {
		c.Registry.Roles[i].RequiredCapabilities = []crew.Capability{"tool_call"}
	}
	for i := range c.Registry.Profiles {
		c.Registry.Profiles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	route := crew.RoleRoutePreference{Role: crew.RoleImplementer, Provider: "openai", Model: observed.Catalog.Models[0].ID, Protocol: studio.CodexProtocol, Effort: observed.Catalog.Models[0].Efforts[0], LocalReserveTokens: 16000, RequiredCapabilities: []crew.Capability{"text", "tool_call"}, FixedAccount: crew.AccountID(account.ID), CatalogRevisions: map[crew.AccountID]string{crew.AccountID(account.ID): observed.Catalog.Revision}, Policy: crew.RoutePolicyReference{ID: "openai", Revision: "1"}}
	c.Routes = []crew.RoleRoutePreference{route}
	first, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	request := localRoleValidation{Project: "project", Revision: first.Revision, Route: route}
	result := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", request)
	if !result.Valid || len(result.Catalogs) != 1 {
		t.Fatalf("overlapping requirements rejected: %+v", result)
	}
	request.Route.Policy.ID = "bogus"
	invalid := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", request)
	if invalid.Valid || invalid.Issues[0].Code != "invalid_route_policy" {
		t.Fatalf("policy dropped by Bridge: %+v", invalid)
	}
}
