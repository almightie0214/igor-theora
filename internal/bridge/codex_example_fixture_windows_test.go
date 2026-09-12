//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProductionNodeRunExample(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one", 1)
	two, tc := fixtureOperatorAccount(t, rt, "two", 1)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	c := productionExample(t, rt, one, two, oc, tc)
	if err = os.WriteFile(filepath.Join(c.Binding.Execution.Workspace, "x"), []byte("example fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := rt.runNodeRun(ctx, c)
	if err != nil || r.Artifacts["result"].ProducerRun == "" {
		t.Fatal("example execution", r, err)
	}
	c.Claim.CommandID = "probe-claim-2"
	r, err = rt.runNodeRun(ctx, c)
	if err != nil || r.Artifacts["result"].ProducerRun == "" {
		t.Fatal("example second account", r, err)
	}
	if f.sends["Bearer synthetic-one"] != 2 || f.sends["Bearer synthetic-two"] != 2 {
		t.Fatal("example rotation")
	}
}

func TestProductionNodeRunBudgetStopClassification(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one", 1)
	two, tc := fixtureOperatorAccount(t, rt, "two", 1)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	c := productionExample(t, rt, one, two, oc, tc)
	c.Binding.Budget.WallMilliseconds = &studio.BudgetLimit{Value: 0, Source: "request", Principal: "operator", Reason: "zero-time probe"}
	r, err := rt.runNodeRun(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = rt.database.QueryRowContext(ctx, `SELECT result FROM flow_runs WHERE id=?`, r.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var settled flow.SettleCommand
	if err = json.Unmarshal(raw, &settled); err != nil {
		t.Fatal(err)
	}
	if settled.Class != "budget_exhausted" || settled.EffectState != "settled" || len(f.bodies) != 0 {
		t.Fatal("budget stop misclassified", settled.Class, settled.EffectState)
	}
	var budget studio.BudgetSummary
	if err = json.Unmarshal([]byte(settled.BudgetEvidence), &budget); err != nil {
		t.Fatal(err)
	}
	if budget.Reason != "time_limit" || !budget.Resumable {
		t.Fatal("Flow lost budget suspension", budget.Reason)
	}
}

func productionExample(t *testing.T, rt *bridgeRuntime, one, two studio.AccountSnapshot, oc, tc studio.CodexObservations) NodeRunCommand {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "examples", "codex-noderun.json"))
	if err != nil {
		t.Fatal(err)
	}
	replacements := strings.NewReplacer("ACCOUNT_1", string(one.ID), "ACCOUNT_2", string(two.ID), "CATALOG_REVISION_1", oc.Catalog.Revision, "CATALOG_REVISION_2", tc.Catalog.Revision, "QUOTA_GROUP_1", one.Spec.QuotaGroup, "QUOTA_GROUP_2", two.Spec.QuotaGroup, "MODEL_ID", "fixture-model", "EFFORT_ID", "high")
	var command NodeRunCommand
	if err = json.Unmarshal([]byte(replacements.Replace(string(raw))), &command); err != nil {
		t.Fatal(err)
	}
	command.Binding.Execution.Workspace = t.TempDir()
	command.Crew.Contracts[0].Repository = command.Binding.Execution.Workspace
	// Graph publication precedes the exact execution-scope preview and approval.
	if _, err = rt.root.flow.Publish(context.Background(), *command.Graph); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, command.Graph.Project)
	return command
}
