//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestGlobalAccountChoicesAcrossTwoProjects(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	a, _ := fixtureOperatorAccount(t, rt, "one")
	b, _ := fixtureOperatorAccount(t, rt, "two")
	api.config.Administrator = false
	config := api.config
	config.Project = "second-project"
	second, otherToken, err := rt.newLocalAPI(config, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	f.mu.Lock()
	before := len(f.paths)
	f.mu.Unlock()
	one := localResult[studio.RoleAccountChoices](t, api, token, "/api/studio/role/accounts", localQuery{Project: "project"})
	two := localResult[studio.RoleAccountChoices](t, second, otherToken, "/api/studio/role/accounts", localQuery{Project: "second-project"})
	if len(one.Accounts) != 2 || !reflect.DeepEqual(one, two) {
		t.Fatal("Project narrowed global accounts")
	}
	raw, _ := json.Marshal(one)
	for _, secret := range []string{a.PrincipalRef, b.PrincipalRef, a.CredentialRevision, b.CredentialRevision, a.Spec.QuotaGroup} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("credential metadata exposed")
		}
	}
	f.mu.Lock()
	after := len(f.paths)
	f.mu.Unlock()
	if after != before {
		t.Fatal("role query observed remote state")
	}
	if w := localRequest(t, api, token, "/api/studio/accounts/connect", localQuery{Project: "project"}); w.Code == 200 {
		t.Fatal("connection command remains")
	}
}
