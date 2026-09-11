//go:build theora_fixture && windows

package bridge

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRoleSaveRevalidatesAndReplaysAcceptedCommand(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: newProductionWireFixture(t)})
	a, observed := fixtureOperatorAccount(t, rt, "save", 1)
	api.config.RoleAccounts = []studio.AccountID{a.ID}
	if err := rt.agents.store.EnsureAccountSelectionPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := crewRuntimeFixture(t)
	for i := range c.Registry.Roles {
		c.Registry.Roles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	for i := range c.Registry.Profiles {
		c.Registry.Profiles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	c.Routes = nil
	first := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", c)
	route := crew.RoleRoutePreference{Role: crew.RoleImplementer, Provider: "openai", Protocol: studio.CodexProtocol, Model: observed.Catalog.Models[0].ID, Effort: "high", Tier: "priority", FixedAccount: crew.AccountID(a.ID), CatalogRevisions: map[crew.AccountID]string{crew.AccountID(a.ID): observed.Catalog.Revision}, Policy: crew.RoutePolicyReference{ID: "openai", Revision: "1"}}
	c.Command, c.ExpectedRevision, c.Routes = "save-fast", first.Revision, []crew.RoleRoutePreference{route}
	c.Routes[0].Tier = "fast" // UI aliases cannot bypass final server validation.
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 409 {
		t.Fatalf("unobserved tier saved: %d %s", w.Code, w.Body.String())
	}
	c.Routes[0].Tier = "priority"
	saved := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", c)
	if saved.Revision != first.Revision+1 || saved.Routes[0].Tier != "priority" {
		t.Fatal("invalid save advanced revision or Fast changed")
	}
	assertRoleReplayAfterCatalogChange(t, api, token, rt, a, c, saved)
}

func assertRoleReplayAfterCatalogChange(t *testing.T, api *LocalAPI, token string, rt *bridgeRuntime, a studio.AccountSnapshot, c crew.PublishCommand, saved crew.ConfigRevision) {
	t.Helper()
	if _, err := rt.agents.store.ConfigureOAuthOperations(context.Background(), studio.OperatorAccountCommand{Command: "catalog-stale", ID: a.ID, ExpectedRevision: a.Revision}, 2, 0); err != nil {
		t.Fatal(err)
	}
	replay := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", c)
	if !reflect.DeepEqual(saved, replay) {
		t.Fatal("catalog invalidation broke accepted command replay")
	}
	c.Command, c.ExpectedRevision = "new-stale-route", saved.Revision
	c.Routes[0].Tier = ""
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 409 {
		t.Fatalf("stale catalog saved: %d %s", w.Code, w.Body.String())
	}
}
