//go:build theora_fixture && windows

package bridge

import (
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestQuotaQueryFallback(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: wire})
	a, old := fixtureOperatorAccount(t, rt, "quota-query")
	// Explicit observation remains the idle/header-missing fallback.
	response := localRequest(t, api, token, "/api/studio/accounts/observe", localAccountObservationRequest{Project: "project", Account: a.ID})
	if response.Code != 200 {
		t.Fatal("explicit observe failed", response.Code)
	}
	wire.mu.Lock()
	before := len(wire.paths)
	wham := 0
	for _, path := range wire.paths {
		if strings.HasSuffix(path, "/wham/usage") {
			wham++
		}
	}
	wire.mu.Unlock()
	if wham < 2 {
		t.Fatal("explicit fallback did not query usage")
	}
	queried := localResult[struct{ Accounts []studio.OperatorAccount }](t, api, token, "/api/studio/accounts/query", localQuery{Project: "project"})
	if len(queried.Accounts) != 1 || queried.Accounts[0].Usage == nil {
		t.Fatal("query dropped stored quota")
	}
	usage := queried.Accounts[0].Usage
	if !usage.ObservedAt.After(old.Quota.ObservedAt) || len(usage.Windows) == 0 {
		t.Fatal("query did not expose latest observation")
	}
	raw := localRequest(t, api, token, "/api/studio/accounts/query", localQuery{Project: "project"})
	if raw.Code != 200 {
		t.Fatal(raw.Code)
	}
	for _, secret := range []string{"fixture-access", "fixture-refresh", "Authorization", "x-codex-", "\"Binding\"", "\"Grant\""} {
		if strings.Contains(raw.Body.String(), secret) {
			t.Fatal("private material in LocalAPI")
		}
	}
	wire.mu.Lock()
	after := len(wire.paths)
	wire.mu.Unlock()
	if after != before {
		t.Fatal("cached query performed HTTP")
	}
}
