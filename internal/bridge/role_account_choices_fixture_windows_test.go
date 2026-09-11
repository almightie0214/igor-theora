//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestRoleAccountChoicesNonAdmin(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	ctx := context.Background()
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: newProductionWireFixture(t)})
	a, observed := fixtureOperatorAccount(t, rt, "allowed", 1)
	_, _ = fixtureOperatorAccount(t, rt, "outside", 1)
	api.config.Administrator = false
	choices := localResult[studio.RoleAccountChoices](t, api, token, "/api/studio/role/accounts", localQuery{Project: "project"})
	if len(choices.Accounts) != 2 || !slices.ContainsFunc(choices.Accounts, func(c studio.RoleAccountChoice) bool {
		return c.ID == a.ID && c.CatalogRevision == observed.Catalog.Revision
	}) {
		t.Fatal(choices)
	}
	raw, _ := json.Marshal(choices)
	for _, private := range []string{a.PrincipalRef, a.CredentialRevision, a.Spec.QuotaGroup} {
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
	if !slices.ContainsFunc(stale.Accounts, func(c studio.RoleAccountChoice) bool {
		return c.ID == a.ID && c.Issue == "catalog_refresh_required" && len(c.Models) == 0
	}) {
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
	route := crew.RoleRoutePreference{Role: crew.RoleImplementer, Provider: "openai", Model: observed.Catalog.Models[0].ID, Protocol: studio.CodexProtocol, Effort: observed.Catalog.Models[0].Efforts[0], Tier: "priority", FixedAccount: crew.AccountID(a.ID), CatalogRevisions: map[crew.AccountID]string{crew.AccountID(a.ID): observed.Catalog.Revision}}
	valid := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", localRoleValidation{Project: "project", Revision: first.Revision, Route: route})
	if !valid.Valid {
		t.Fatal(valid)
	}
	c.Command, c.ExpectedRevision, c.Routes = "editor-route", first.Revision, []crew.RoleRoutePreference{route}
	localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", c)
}

func assertGlobalAccountCommandsDenied(t *testing.T, api *LocalAPI, token string, id studio.AccountID) {
	t.Helper()
	for _, path := range []string{"query", "observe", "login/begin", "command"} {
		w := localRequest(t, api, token, "/api/studio/accounts/"+path, map[string]any{"Project": "project", "Account": id})
		if w.Code != 403 {
			t.Fatal("global account authority widened", path, w.Code)
		}
	}
	if w := localRequest(t, api, token, "/api/studio/role/accounts", localQuery{Project: "foreign"}); w.Code != 403 {
		t.Fatal("foreign project admitted")
	}
}
