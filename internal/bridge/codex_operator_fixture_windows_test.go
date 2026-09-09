//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func fixtureOperatorCall(t *testing.T, h *OperatorCommands, token string, c operatorCommand, out any) {
	t.Helper()
	raw, _ := json.Marshal(c)
	r := httptest.NewRequest("POST", h.origin+"/operator/accounts", strings.NewReader(string(raw)))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Origin", h.origin)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("operator %s status %d", c.Action, w.Code)
	}
	if out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
		t.Fatal("invalid operator response")
	}
}

func fixtureOperatorAccount(t *testing.T, rt *bridgeRuntime, name string, capacity ...uint32) (studio.AccountSnapshot, studio.CodexObservations) {
	t.Helper()
	h, token, err := NewOperatorCommands(rt.agents.store, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var op studio.OperatorAccount
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "create", Action: "create", Name: name}, &op)
	var login loginHandoff
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "begin", Action: "begin", Account: op.ID, Revision: op.Revision}, &login)
	u, err := url.Parse(login.URL)
	if err != nil {
		t.Fatal(err)
	}
	callback := u.Query().Get("redirect_uri") + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&code=" + name
	response, err := http.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	status := studio.OAuthAttemptStatus{}
	for i := 0; ; i++ {
		fixtureOperatorCall(t, h, token, operatorCommand{RequestID: fmt.Sprintf("status-%d", i), Action: "status", Attempt: login.ID}, &status)
		if status.State == "activated" {
			break
		}
		if i >= 100 || (status.State != "waiting" && status.State != "verifying") {
			t.Fatal("activation", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	a, err := rt.agents.store.Account(context.Background(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	concurrency := uint32(2)
	if len(capacity) != 0 {
		concurrency = capacity[0]
	}
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "configure", Action: "configure", Account: a.ID, Revision: a.Revision, Concurrency: concurrency}, nil)
	var observed studio.CodexObservations
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "observe", Action: "observe", Account: a.ID}, &observed)
	a, err = rt.agents.store.Account(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return a, observed
}

func fixtureProductionBinding(t *testing.T, rt *bridgeRuntime, accounts []studio.AccountSnapshot, catalogs []studio.CodexObservations) AgentBinding {
	t.Helper()
	ctx := context.Background()
	_, err := rt.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "operator", Administrator: true}, studio.RotationCommand{Command: "rotation", Provider: "openai", Mode: studio.RotationSequential})
	if err != nil {
		t.Fatal(err)
	}
	pool := []crew.AccountID{}
	revisions := map[crew.AccountID]string{}
	for i, a := range accounts {
		pool = append(pool, crew.AccountID(a.ID))
		revisions[crew.AccountID(a.ID)] = catalogs[i].Catalog.Revision
		if err = rt.root.flow.ConfigureCallRoute(ctx, flow.CallRoute{Provider: "openai", Group: a.Spec.QuotaGroup, Account: string(a.ID), Model: "fixture-model"}, flow.CallLimits{Provider: 2, Group: 2, Account: 2, Model: 2}); err != nil {
			t.Fatal(err)
		}
	}
	pub := crewRuntimeFixture(t)
	// This fixture explicitly publishes the supported text/function subset.
	// Default roles requiring server structured output must remain unavailable.
	for i := range pub.Registry.Roles {
		pub.Registry.Roles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	for i := range pub.Routes {
		pub.Routes[i] = crew.RoleRoutePreference{Role: pub.Routes[i].Role, Provider: "openai", Model: "fixture-model", ApprovedPool: pool, Protocol: studio.CodexProtocol, Effort: "high", LocalReserveTokens: 16000, CatalogRevisions: revisions, Policy: crew.RoutePolicyReference{ID: "openai", Revision: "1"}}
	}
	revision, err := rt.root.crew.Publish(ctx, pub)
	if err != nil {
		t.Fatal(err)
	}
	return AgentBinding{ExecutorKey: "test-script", Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Profile: crew.ProfileID(crew.RoleReviewer), Tools: []crew.ToolID{"workspace.read"}}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "fixture-policy", WallMilliseconds: &studio.BudgetLimit{Value: 120000, Source: "fixture", Principal: "fixture", Reason: "bounded current fixture"}}, Progress: studio.ProgressPolicy{Revision: "fixture", WindowSteps: 10}, Output: flow.Port{Name: "out", Type: "text", Version: 1}, Outcome: "done"}
}
