//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func updateClaimBudgetFixture(t *testing.T, rt *bridgeRuntime, revision uint64, concurrency int) flow.ExecutionPolicyReceipt {
	t.Helper()
	steps := uint64(7)
	limits := flow.ExecutionLimits{Concurrency: concurrency, Budget: flow.ExecutionBudget{MaxSteps: &steps}}
	ceiling := flow.ExecutionLimits{Concurrency: 3}
	caller := flow.ExecutionPolicyCaller{Project: "project", Principal: "operator", Operator: true, AuthorityRevision: "crew", CrewCeiling: ceiling, ProjectCeiling: ceiling}
	policy, err := rt.root.flow.UpdateExecutionPolicy(context.Background(), caller, flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: string(rune('a' + revision)), ExpectedRevision: revision, Limits: limits, Reason: "update concurrency"})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func claimBudgetLoopFixture(t *testing.T, rt *bridgeRuntime, run string) (studio.RunManifest, studio.LoopResult) {
	t.Helper()
	var manifest studio.RunManifest
	var result studio.LoopResult
	var admission, raw []byte
	if err := rt.database.QueryRow(`SELECT run_id,admission,result FROM studio_runs JOIN studio_loops USING(run_id) WHERE node_run=?`, run).Scan(&manifest.ID, &admission, &raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(admission, &manifest.Admission); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return manifest, result
}

func TestClaimPolicyConcurrencyChangeContinuesFixBudget(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: implementWireFixture{wire}})
	account, catalog := fixtureOperatorAccount(t, rt, "budget")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{account}, []studio.CodexObservations{catalog})
	binding.Crew.Profile = crew.ProfileID(crew.RoleImplementer)
	binding.Output = flow.Port{Name: "implementation", Type: "flow.development.implementation", Version: 1}
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	b := fixDispatchBundle()
	if _, err := rt.root.flow.Publish(ctx, flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	updateClaimBudgetFixture(t, rt, 1, 2)
	settleDispatchContext(t, rt, b)
	original, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "implement", ReplayClass: flow.ReplaySideEffectFree}, binding)
	if err != nil {
		t.Fatal(err)
	}
	previous, before := claimBudgetLoopFixture(t, rt, original.RunID)
	dispatchFixReview(t, rt, previous, original.Artifacts["implementation"])
	policy := updateClaimBudgetFixture(t, rt, 2, 3)
	binding.FixPreviousLane, binding.Outcome = &previous.Admission.Lane, "fixed"
	fixed, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fix", ReplayClass: flow.ReplaySideEffectFree}, binding)
	if err != nil {
		t.Fatal(err)
	}
	current, after := claimBudgetLoopFixture(t, rt, fixed.RunID)
	assertClaimBudgetContinuation(t, previous, current, before, after, policy)
	if fixed.Expansion == nil {
		t.Fatal("Fix failed to settle", fixed)
	}
}

func assertClaimBudgetContinuation(t *testing.T, previous, current studio.RunManifest, before, after studio.LoopResult, policy flow.ExecutionPolicyReceipt) {
	t.Helper()
	if before.Budget == nil || before.Budget.Steps == 0 || after.Budget == nil || after.Budget.Steps <= before.Budget.Steps {
		t.Fatal("usage not accumulated", before, after)
	}
	if before.Budget.Identity != after.Budget.Identity || !reflect.DeepEqual(before.Budget.Limits, after.Budget.Limits) || after.Budget.ApprovalReference != "" {
		t.Fatal("accounting changed", before.Budget, after.Budget)
	}
	if !reflect.DeepEqual(after.Budget.InvocationMeters[:len(before.Budget.InvocationMeters)], before.Budget.InvocationMeters) {
		t.Fatal("prior meters lost")
	}
	if current.Admission.Budget.PreviousRun != previous.ID || current.Admission.Origin.NodeRun.BudgetReference != "" {
		t.Fatal("lineage changed")
	}
	var pinned flow.ExecutionPolicyReceipt
	if err := json.Unmarshal(current.Admission.Origin.NodeRun.ExecutionPolicy, &pinned); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pinned, policy) {
		t.Fatal("latest policy not pinned")
	}
}
