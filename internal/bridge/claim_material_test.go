package bridge

import (
	"context"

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
	approveFlowFixture(t, rt.root.flow, bundle.Project)
	producer := harnessClaim(t, rt.root.flow, "producer")
	harnessSettle(t, rt.root.flow, producer)
	q := harnessClaim(t, rt.root.flow, "consumer")
	publish := crewRuntimeFixture(t)
	for i := range publish.Routes {
		publish.Routes[i].FixedAccount = crew.AccountID("account-reference")
		publish.Routes[i].CatalogRevisions = map[crew.AccountID]string{"account-reference": "catalog"}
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
	if m.Admission.Origin.NodeRun.Material.GoalObjective != bundle.Objective {
		t.Fatal("claim objective lost")
	}

}

func claimObjectiveBody(label string) string {
	return "  " + label + "\n" + strings.Repeat("Preserve the full task instructions. ", 12) + "\n  "
}
