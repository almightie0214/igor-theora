package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestClaimPolicyPreservesStricterBudgetAndLineage(t *testing.T) {
	value := uint64(7)
	policy := flow.ExecutionPolicyReceipt{Limits: flow.ExecutionLimits{Budget: flow.ExecutionBudget{InputTokens: &value}}}
	strict := &studio.BudgetLimit{Value: 3, Source: "adapter"}
	budget := studio.BudgetSnapshot{Source: "existing", PreviousRun: "prior", InputTokens: strict, Allocation: &budgetplan.Policy{Reference: "automatic", Supervisor: "contract"}, Supervisor: []byte("retained snapshot")}
	got := claimBudget(policy, budget)
	if got.InputTokens != strict || got.PreviousRun != budget.PreviousRun || got.Source != budget.Source {
		t.Fatal(got)
	}
	if got.Allocation != budget.Allocation || string(got.Supervisor) != string(budget.Supervisor) || got.OutputTokens != nil {
		t.Fatal("strict ceilings changed token allocation authority", got)
	}
}

func TestClaimPolicyAccountingIgnoresNonBudgetEdits(t *testing.T) {
	value := uint64(7)
	policy := flow.ExecutionPolicyReceipt{Project: "project", Revision: 1, Principal: "first", Reason: "initial", Digest: [32]byte{1}, Limits: flow.ExecutionLimits{Concurrency: 1, Budget: flow.ExecutionBudget{InputTokens: &value, OutputTokens: &value, ReasoningTokens: &value, CostMicros: &value, WallMilliseconds: &value}}}
	adapter := studio.BudgetSnapshot{Source: "adapter"}
	before := claimBudget(policy, adapter)
	policy.Revision, policy.Digest, policy.Principal, policy.Reason = 2, [32]byte{2}, "second", "concurrency change"
	policy.Limits.Concurrency = 3
	if after := claimBudget(policy, adapter); !reflect.DeepEqual(before, after) {
		t.Fatal("non-budget edit changed accounting provenance", before, after)
	}
	changed := uint64(8)
	policy.Limits.Budget.InputTokens = &changed
	if reflect.DeepEqual(before, claimBudget(policy, adapter)) {
		t.Fatal("changed ceiling hidden from Studio approval fence")
	}
}

func TestClaimPolicyCapsStudioBudget(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	limits := flow.ExecutionLimits{Concurrency: 2}
	ceiling := limits
	tokens := uint64(7)
	limits.Budget.InputTokens = &tokens
	caller := flow.ExecutionPolicyCaller{Project: "project", Principal: "operator", Operator: true, AuthorityRevision: "crew-1", CrewCeiling: ceiling, ProjectCeiling: ceiling}
	_, err = rt.root.flow.UpdateExecutionPolicy(ctx, caller, flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "bounded", ExpectedRevision: 1, Limits: limits, Reason: "bounded execution"})
	if err != nil {
		t.Fatal(err)
	}
	q := harnessClaim(t, rt.root.flow, "bounded-claim")
	publish := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, publish)
	if err != nil {
		t.Fatal(err)
	}
	binding := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(publish.Registry.Roles[0].ID)}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "project"}}
	manifest, err := rt.agents.admit(ctx, q, binding)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Admission.Origin.NodeRun.ScopeRevision != q.ScopeRevision || len(manifest.Admission.Origin.NodeRun.ExecutionPolicy) == 0 {
		t.Fatal("manifest lost admission identity")
	}
	budget := manifest.Admission.Budget
	if budget.InputTokens == nil || budget.InputTokens.Value != 7 || budget.InputTokens.Principal != "Flow" {
		t.Fatalf("policy bypassed: %+v", budget)
	}
}
