package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIAccountsOwnerAndSafety(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	route := "/api/studio/accounts/command"
	create := map[string]any{"Project": "project", "Command": "account-create", "Action": "create", "Name": "primary"}
	first := localRequest(t, api, token, route, create)
	if first.Code != 200 {
		t.Fatalf("create: %d %s", first.Code, first.Body.String())
	}
	var receipt struct {
		Command string
		Action  string
		Account studio.OperatorAccount
	}
	if err := json.Unmarshal(first.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Command != "account-create" || receipt.Account.Revision != 1 {
		t.Fatal("missing owner receipt")
	}
	if again := localRequest(t, api, token, route, create); again.Body.String() != first.Body.String() {
		t.Fatal("replay changed receipt")
	}
	rename := map[string]any{"Project": "project", "Command": "rename", "Action": "rename", "Account": receipt.Account.ID, "Revision": 1, "Name": "renamed"}
	if w := localRequest(t, api, token, route, rename); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	rename["Command"] = "stale"
	if w := localRequest(t, api, token, route, rename); w.Code != 409 {
		t.Fatal("stale accepted", w.Code)
	}
	assertAccountInputSafety(t, api, token, route)
	assertAccountDisable(t, api, token, route, receipt.Account.ID)
	assertAccountAuthority(t, api, token, route, create)
}

func assertAccountInputSafety(t *testing.T, api *LocalAPI, token, route string) {
	t.Helper()
	for _, field := range []string{"Secret", "Credential", "QuotaGroup", "Active", "Administrator", "Concurrency", "Capacity"} {
		bad := map[string]any{"Project": "project", "Command": "bad", "Action": "rename", field: "must-not-echo"}
		w := localRequest(t, api, token, route, bad)
		if w.Code != 400 || strings.Contains(w.Body.String(), "must-not-echo") {
			t.Fatal("unsafe input", field, w.Code)
		}
	}
	for _, action := range []string{"delete", "move", "cancel"} {
		if w := localRequest(t, api, token, route, map[string]any{"Project": "project", "Command": action, "Action": action}); w.Code != 409 {
			t.Fatal("unsafe action", action, w.Code)
		}
	}
}

func assertAccountDisable(t *testing.T, api *LocalAPI, token, route string, id studio.AccountID) {
	t.Helper()
	disable := map[string]any{"Project": "project", "Command": "disable", "Action": "disable", "Account": id, "Revision": 2}
	if w := localRequest(t, api, token, route, disable); w.Code != 200 {
		t.Fatal(w.Code)
	}
	query := localRequest(t, api, token, "/api/studio/accounts/query", map[string]string{"Project": "project"})
	if query.Code != 200 || !strings.Contains(query.Body.String(), "renamed") || !strings.Contains(query.Body.String(), `"Active":false`) {
		t.Fatal(query.Code, query.Body.String())
	}
}

func assertAccountAuthority(t *testing.T, api *LocalAPI, token, route string, create any) {
	t.Helper()
	api.config.Administrator = false
	if w := localRequest(t, api, token, route, create); w.Code != 403 {
		t.Fatal("nonadmin mutation", w.Code)
	}
	if w := localRequest(t, api, token, "/api/studio/accounts/query", map[string]string{"Project": "project"}); w.Code != 403 {
		t.Fatal("nonadmin query", w.Code)
	}
	api.config.Administrator = true
	api.config.Mutations = false
	if w := localRequest(t, api, token, route, create); w.Code != 403 {
		t.Fatal("read-only mutation", w.Code)
	}
}
