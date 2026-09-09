package bridge

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIAccountLoginNewSession(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	account, err := rt.agents.store.CreateOAuthAccount(context.Background(), studio.OperatorAccountCommand{Command: "new-session-account", Name: "account"})
	if err != nil {
		t.Fatal(err)
	}
	api.session.acquisition = &loginFixture{}
	begin := localLoginCommand{Project: "project", RequestID: "first", Account: account.ID, Revision: account.Revision}
	if w := localRequest(t, api, token, "/api/studio/accounts/login/begin", begin); w.Code != 200 {
		t.Fatal(w.Code)
	}
	renewed, renewedToken, err := rt.newLocalAPI(api.config, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer renewed.Close()
	fresh := &loginFixture{}
	renewed.session.acquisition = fresh
	status := localRequest(t, renewed, renewedToken, "/api/studio/accounts/login/status", localLoginCommand{Project: "project", RequestID: "status", Attempt: "attempt"})
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"State":"untracked"`) {
		t.Fatal(status.Code)
	}
	if fresh.begins != 0 || fresh.cancels != 0 {
		t.Fatal("untracked lookup caused side effect")
	}
	begin.RequestID = "new-explicit-login"
	if w := localRequest(t, renewed, renewedToken, "/api/studio/accounts/login/begin", begin); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if fresh.begins != 1 {
		t.Fatal("new session cannot begin")
	}
}

func assertUntrackedLogin(t *testing.T, api *LocalAPI, token, route string, query map[string]any) {
	t.Helper()
	query["Attempt"] = "foreign"
	w := localRequest(t, api, token, route, query)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"State":"untracked"`) || strings.Contains(w.Body.String(), "private") {
		t.Fatal("unowned attempt must explicitly end local tracking without disclosing status", w.Code)
	}
}

func TestLocalAPIAccountLoginOneShotAndStatusIsolation(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	a, err := rt.agents.store.CreateOAuthAccount(context.Background(), studio.OperatorAccountCommand{Command: "login-target", Name: "target"})
	if err != nil {
		t.Fatal(err)
	}
	fixture := &loginFixture{}
	api.session.acquisition = fixture
	c := map[string]any{"Project": "project", "RequestID": "begin", "Account": a.ID, "Revision": a.Revision}
	route := "/api/studio/accounts/login/"
	first := localRequest(t, api, token, route+"begin", c)
	if first.Code != 200 || !strings.Contains(first.Body.String(), "state=private") {
		t.Fatal(first.Code, first.Body.String())
	}
	if w := localRequest(t, api, token, route+"begin", c); w.Code != 409 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("login replay", w.Code)
	}
	if fixture.begins != 1 {
		t.Fatal("repeated acquisition")
	}
	for _, action := range []string{"status", "cancel"} {
		query := map[string]any{"Project": "project", "RequestID": action, "Attempt": "attempt"}
		w := localRequest(t, api, token, route+action, query)
		if w.Code != 200 || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "URL") {
			t.Fatal("login material read back", w.Code)
		}
		assertUntrackedLogin(t, api, token, route+action, query)
	}
	query := localRequest(t, api, token, "/api/studio/accounts/query", map[string]string{"Project": "project"})
	if strings.Contains(query.Body.String(), "private") {
		t.Fatal("account query login material")
	}
	api.config.Mutations = false
	c["RequestID"] = "read-only"
	if w := localRequest(t, api, token, route+"begin", c); w.Code != 403 {
		t.Fatal("read-only begin", w.Code)
	}
	if fixture.begins != 1 {
		t.Fatal("read-only acquisition")
	}
}
