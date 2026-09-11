package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

func TestConnectedAccountSelectionDoesNotExpandOtherAccounts(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	api.config.RoleAccounts = nil
	ctx := context.Background()
	if err := rt.root.crew.ConnectAccount(ctx, "project", "account"); err != nil {
		t.Fatal(err)
	}
	c := crewRuntimeFixture(t)
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	c.Command = "other"
	c.ExpectedRevision = 1
	c.Routes[0].FixedAccount = "unconnected"
	c.Routes[0].CatalogRevisions = map[crew.AccountID]string{"unconnected": "catalog"}
	if w := localRequest(t, api, token, "/api/crew/publish", c); w.Code != 403 {
		t.Fatal("expanded authority", w.Code)
	}
	a, err := rt.agents.store.CreateOAuthAccount(ctx, studio.OperatorAccountCommand{Command: "inactive", Name: "inactive"})
	if err != nil {
		t.Fatal(err)
	}
	request := localAccountObservationRequest{Project: "project", Account: a.ID}
	if w := localRequest(t, api, token, "/api/studio/accounts/connect", request); w.Code == 200 {
		t.Fatal("inactive connection accepted")
	}
	api.config.Administrator = false
	if w := localRequest(t, api, token, "/api/studio/accounts/connect", request); w.Code != 403 {
		t.Fatal("nonadmin connection accepted")
	}
}
