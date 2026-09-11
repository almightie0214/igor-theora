package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRoleRequirementsAreASet(t *testing.T) {
	c := crewRuntimeFixture(t)
	r := c.Routes[0]
	r.RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	c.Registry.Roles[0].RequiredCapabilities = []crew.Capability{"tool_call"}
	c.Registry.Profiles[0].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	h := &LocalAPI{}
	check, _ := h.roleRouteCheck(crew.ConfigRevision{Registry: c.Registry, Routes: c.Routes}, r)
	if !reflect.DeepEqual(check.Required, []studio.Capability{"text", "tool_call"}) {
		t.Fatalf("requirements not union: %v", check.Required)
	}
}

func TestRoleAccountPublishReplayAfterRemoval(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	c := crewRuntimeFixture(t)
	for i := range c.Routes {
		c.Routes[i].FixedAccount = "preexisting"
		c.Routes[i].CatalogRevisions = map[crew.AccountID]string{"preexisting": "catalog"}
	}
	first, err := rt.root.crew.Publish(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "edit-preexisting", first.Revision
	c.Routes[0].Model = "edited-model"
	accepted, err := rt.root.crew.Publish(context.Background(), c) // historical accepted command; replay must not revalidate catalog
	if err != nil {
		t.Fatal(err)
	}
	removed := c
	removed.Command, removed.ExpectedRevision, removed.Routes = "remove-routes", accepted.Revision, nil
	localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", removed)
	replay := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", c)
	if !reflect.DeepEqual(accepted, replay) {
		t.Fatal("later removal broke immutable command replay")
	}
	c.Routes[0].Model = "changed-payload"
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 409 {
		t.Fatal("command payload conflict bypassed")
	}
	c.Command = "stale-new-command"
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 409 {
		t.Fatal("stale write bypassed")
	}
}

func TestRoleAccountPublishEmptyAllowlist(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	api.config.RoleAccounts = nil // trusted session configuration before any request
	if w := localRequest(t, api, token, "/api/crew/publish", crewRuntimeFixture(t)); w.Code != 403 {
		t.Fatal("empty allowlist admitted bootstrap accounts")
	}
}

func TestRoleAccountPublishCannotExpandApproval(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	ctx := context.Background()
	c := crewRuntimeFixture(t)
	first, err := rt.root.crew.Publish(ctx, c) // trusted bootstrap, not HTTP authority
	if err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "inject-account", first.Revision
	c.Routes[0].FixedAccount = "outside"
	c.Routes[0].CatalogRevisions = map[crew.AccountID]string{"outside": "catalog"}
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 403 {
		t.Fatalf("allowlist bypass: %d %s", w.Code, w.Body.String())
	}
	current := localResult[crew.ConfigRevision](t, api, token, "/api/crew/current", localQuery{Project: "project"})
	if current.Revision != first.Revision {
		t.Fatal("rejected publish advanced Crew")
	}
	result := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", localRoleValidation{Project: "project", Revision: current.Revision, Route: c.Routes[0]})
	if len(result.Issues) != 1 || result.Issues[0].Code != "account_not_allowed" {
		t.Fatalf("injected account laundered: %+v", result)
	}
}
