package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestClaimObjectiveContextCanary(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	bundle := harnessBundle()
	bundle.Objective = claimObjectiveBody("scripted graph")
	bundle.Tasks[0].Objective = claimObjectiveBody("branch")
	if _, err = rt.root.flow.Publish(ctx, flow.PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	producer := harnessClaim(t, rt.root.flow, "producer")
	harnessSettle(t, rt.root.flow, producer)
	q := harnessClaim(t, rt.root.flow, "consumer")
	account, err := rt.agents.store.PublishAccount(ctx, studio.AccountCommand{Command: "account", Spec: studio.AccountSpec{Provider: "openai", Name: "fixture", QuotaGroup: "org", Active: true, Auth: studio.AuthRequired, Models: []string{"gpt-4.1-2025-04-14"}, Concurrency: 1, Capabilities: []studio.Capability{studio.Text}}})
	if err != nil {
		t.Fatal(err)
	}
	account, err = rt.agents.store.ReplaceCredential(ctx, account.ID, account.Revision, studio.NewCredentialInput([]byte("local-fixture-only")))
	if err != nil {
		t.Fatal(err)
	}
	// Historical API-key fixture only; metadata commands cannot authenticate.
	account.Spec.Auth = studio.AuthReady
	account.Revision++
	rawAccount, _ := json.Marshal(account)
	_, err = rt.database.ExecContext(ctx, `INSERT INTO studio_accounts VALUES(?,?,?,?,?)`, account.ID, account.Revision, "authenticated", []byte(`{}`), rawAccount)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "operator", Administrator: true}, studio.RotationCommand{Command: "rotation", Provider: "openai", Mode: studio.RotationSequential})
	if err != nil {
		t.Fatal(err)
	}
	if err = rt.root.flow.ConfigureCallRoute(ctx, flow.CallRoute{Provider: "openai", Group: "org", Account: string(account.ID), Model: "gpt-4.1-2025-04-14"}, flow.CallLimits{Provider: 1, Group: 1, Account: 1, Model: 1}); err != nil {
		t.Fatal(err)
	}
	publish := crewRuntimeFixture(t)
	for i := range publish.Routes {
		publish.Routes[i].FixedAccount = crew.AccountID(account.ID)
		publish.Routes[i].Provider = "openai"
		publish.Routes[i].Model = "gpt-4.1-2025-04-14"
		publish.Routes[i].Policy.Revision = "1"
		publish.Routes[i].Policy.ID = "openai"
	}
	revision, err := rt.root.crew.Publish(ctx, publish)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Profile: crew.ProfileID(crew.RoleReviewer)}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "project"}}
	m, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	assertClaimScope(t, rt, q)
	assertClaimHTTP(t, rt, m)

}

func claimObjectiveBody(label string) string {
	return "  " + label + "\n" + strings.Repeat("Preserve the full task instructions. ", 12) + "\n  "
}

func assertClaimEnvelope(t *testing.T, body []byte) {
	t.Helper()
	var envelope struct{ Messages []studio.ChatMessage }
	if err := json.Unmarshal(body, &envelope); err != nil || len(envelope.Messages) == 0 {
		t.Fatal("invalid provider envelope", err)
	}
	var admission studio.AdmissionSnapshot
	if err := json.Unmarshal([]byte(envelope.Messages[0].Content), &admission); err != nil {
		t.Fatal(err)
	}
	if admission.Origin.NodeRun == nil || admission.Origin.NodeRun.Material == nil {
		t.Fatal("missing task material in HTTP envelope")
	}
	material := admission.Origin.NodeRun.Material
	if material.GoalObjective != claimObjectiveBody("scripted graph") || material.TaskObjective != claimObjectiveBody("branch") {
		t.Fatal("HTTP envelope changed multiline objective bodies")
	}
	for _, canary := range []string{"scripted graph", "branch", "left"} {
		if !strings.Contains(string(body), canary) {
			t.Fatalf("provider envelope missing claim canary %q", canary)
		}
	}
}
