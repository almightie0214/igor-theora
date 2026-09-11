//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"strings"
	"testing"
)

func TestRoleAccountChoicesNonAdmin(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	ctx := context.Background()
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: newProductionWireFixture(t)})
	a, observed := fixtureOperatorAccount(t, rt, "allowed", 1)
	other, _ := fixtureOperatorAccount(t, rt, "outside", 1)
	if err := rt.root.crew.ConnectAccount(ctx, "project", crew.AccountID(a.ID)); err != nil {
		t.Fatal(err)
	}
	if err := rt.agents.store.EnsureAccountSelectionPolicy(ctx); err != nil {
		t.Fatal(err)
	}
	api.config.Administrator, api.config.RoleAccounts = false, nil
	choices := localResult[studio.RoleAccountChoices](t, api, token, "/api/studio/role/accounts", localQuery{Project: "project"})
	if len(choices.Accounts) != 1 || choices.Accounts[0].ID != a.ID || choices.Accounts[0].CatalogRevision != observed.Catalog.Revision {
		t.Fatal(choices)
	}
	raw, _ := json.Marshal(choices)
	for _, private := range []string{string(other.ID), a.PrincipalRef, a.CredentialRevision, a.Spec.QuotaGroup} {
		if strings.Contains(string(raw), private) {
			t.Fatal("private account evidence disclosed")
		}
	}
	assertNonAdminRolePublish(t, api, token, rt, a, observed)
	assertGlobalAccountCommandsDenied(t, api, token, a.ID)
	if _, err := rt.agents.store.ConfigureOAuthOperations(ctx, studio.OperatorAccountCommand{Command: "invalidate", ID: a.ID, ExpectedRevision: a.Revision}, 2, 0); err != nil {
		t.Fatal(err)
	}
	stale := localResult[studio.RoleAccountChoices](t, api, token, "/api/studio/role/accounts", localQuery{Project: "project"})
	if stale.Accounts[0].Issue != "catalog_refresh_required" || len(stale.Accounts[0].Models) != 0 {
		t.Fatal("stale catalog advertised", stale)
	}
}

func assertNonAdminRolePublish(t *testing.T, api *LocalAPI, token string, rt *bridgeRuntime, a studio.AccountSnapshot, observed studio.CodexObservations) {
	t.Helper()
	c := crewRuntimeFixture(t)
	for i := range c.Registry.Roles {
		c.Registry.Roles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	for i := range c.Registry.Profiles {
		c.Registry.Profiles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	c.Routes = nil
	first, err := rt.root.crew.Publish(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	route := crew.RoleRoutePreference{Role: crew.RoleImplementer, Provider: "openai", Model: observed.Catalog.Models[0].ID, Protocol: studio.CodexProtocol, Effort: observed.Catalog.Models[0].Efforts[0], LocalReserveTokens: 16000, FixedAccount: crew.AccountID(a.ID), CatalogRevisions: map[crew.AccountID]string{crew.AccountID(a.ID): observed.Catalog.Revision}, Policy: crew.RoutePolicyReference{ID: "openai", Revision: "1"}}
	valid := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", localRoleValidation{Project: "project", Revision: first.Revision, Route: route})
	if !valid.Valid {
		t.Fatal(valid)
	}
	c.Command, c.ExpectedRevision, c.Routes = "editor-route", first.Revision, []crew.RoleRoutePreference{route}
	localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", c)
}

func assertGlobalAccountCommandsDenied(t *testing.T, api *LocalAPI, token string, id studio.AccountID) {
	t.Helper()
	for _, path := range []string{"query", "connections", "connect", "observe", "login/begin", "command"} {
		w := localRequest(t, api, token, "/api/studio/accounts/"+path, map[string]any{"Project": "project", "Account": id})
		if w.Code != 403 {
			t.Fatal("global account authority widened", path, w.Code)
		}
	}
	if w := localRequest(t, api, token, "/api/studio/role/accounts", localQuery{Project: "foreign"}); w.Code != 403 {
		t.Fatal("foreign project admitted")
	}
}
