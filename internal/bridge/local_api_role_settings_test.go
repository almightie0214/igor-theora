package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestLocalAPIRoleSettingsCurrentAndValidation(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	c := crewRuntimeFixture(t)
	first, err := rt.root.crew.Publish(context.Background(), c) // unobserved trusted seed for negative validation
	if err != nil {
		t.Fatal(err)
	}
	current := localResult[crew.ConfigRevision](t, api, token, "/api/crew/current", localQuery{Project: "project"})
	if !reflect.DeepEqual(first, current) {
		t.Fatal("current differs from owner")
	}
	request := localRoleValidation{Project: "project", Revision: first.Revision, Route: first.Routes[0]}
	result := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", request)
	if result.Valid || len(result.Issues) == 0 {
		t.Fatal("unobserved route accepted")
	}
	after, err := rt.root.crew.QueryCurrent(context.Background(), "project")
	if err != nil || !reflect.DeepEqual(first, after) {
		t.Fatal("validation mutated configuration")
	}
	request.Route.FixedAccount = "not-approved"
	request.Route.CatalogRevisions = map[crew.AccountID]string{"not-approved": "catalog"}
	denied := localResult[localRoleValidationResult](t, api, token, "/api/studio/role/validate", request)
	if denied.Valid || len(denied.Issues) != 1 || denied.Issues[0].Code != "unsupported_provider_protocol_capability" {
		t.Fatal("unobserved route accepted")
	}
	request.Revision++
	if w := localRequest(t, api, token, "/api/studio/role/validate", request); w.Code != 409 {
		t.Fatal("stale revision accepted")
	}
	request.Project = "other"
	if w := localRequest(t, api, token, "/api/studio/role/validate", request); w.Code != 403 {
		t.Fatal(w.Code)
	}
}
