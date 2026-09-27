//go:build theora_fixture && windows

package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProductionAccountCapacityRequiresExplicitTaskResume(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { rt.Close() }()
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	a, o := fixtureOperatorAccount(t, rt, "one")
	b, p := fixtureOperatorAccount(t, rt, "two")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{a, b}, []studio.CodexObservations{o, p})
	if err := os.WriteFile(filepath.Join(binding.Execution.Workspace, "x"), []byte("preserved workspace"), 0600); err != nil {
		t.Fatal(err)
	}
	rt.agents = newAgentRuntime(rt.root)
	port := selectionReservationPort(rt.root.flow)
	port.Availability = func(context.Context, studio.SelectionRoute) (studio.SelectionCapacity, error) {
		return studio.SelectionCapacity{Available: false, Capacity: 2}, nil
	}
	rt.agents.executor = studio.NewAgentExecutor(rt.agents.store, port)
	publishProductionNodes(t, rt)
	settled, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "cancel-unavailable"}, binding)
	if err != nil || settled.RunID == "" {
		t.Fatal(settled, err)
	}
	run := settled.RunID
	assertAccountCapacityStopped(t, rt, run)
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	rt.agents = newAgentRuntime(rt.root)
	verifyProductionExplicitResume(t, rt, binding, run, f)
}

func assertAccountCapacityStopped(t *testing.T, rt *bridgeRuntime, run string) {
	t.Helper()
	detail, err := rt.root.flow.QueryRunDetail(t.Context(), "project", "goal", run)
	if err != nil {
		t.Fatal(err)
	}
	target := flow.ExecutionTarget{Project: "project", Goal: "goal", Task: detail.Run.Task}
	query, err := rt.root.flow.QueryExecutionTargetEvidence(t.Context(), target)
	if err != nil || !query.Hold.Active || query.Hold.Reason != "account unavailable" {
		t.Fatal("account exhaustion did not stop the Task", query, err)
	}
	page, err := rt.agents.store.QueryExecutionRuns(t.Context(), "project", []string{run}, 0, 10)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].Loop == nil || page.Runs[0].Loop.State != "terminal" || page.Runs[0].Loop.Wait != nil {
		t.Fatal("account exhaustion left an availability waiter", page.Runs, err)
	}
}

func verifyProductionExplicitResume(t *testing.T, rt *bridgeRuntime, b AgentBinding, run string, f *productionWireFixture) {
	t.Helper()
	ctx := context.Background()
	assertAccountCapacityStopped(t, rt, run)
	detail, err := rt.root.flow.QueryRunDetail(ctx, "project", "goal", run)
	if err != nil {
		t.Fatal(err)
	}
	target := flow.ExecutionTarget{Project: "project", Goal: "goal", Task: detail.Run.Task}
	caller := flow.ExecutionPolicyCaller{Project: "project", Principal: "operator", Operator: true, AuthorityRevision: "test"}
	preview, err := rt.root.flow.PreviewExecutionStart(ctx, caller, flow.ExecutionStartPreviewRequest{Target: target})
	if err != nil {
		t.Fatal(err)
	}
	command := flow.StartExecutionCommand{Target: target, CommandID: "explicit-resume", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "fixture explicit resume"}
	if _, err = (&developmentSession{rt: rt}).startExecution(ctx, caller, command); err != nil {
		t.Fatal(err)
	}
	claim, err := rt.root.flow.Claim(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "resume", Resources: map[flow.NodeID]flow.ExecutionResources{detail.Run.Node: {WritePaths: []string{b.Execution.Workspace}}}})
	if err != nil || claim.Request == nil || claim.Request.RunID == run || claim.Request.ContinuationRun != run {
		t.Fatal(claim, err)
	}
	result, err := withAgentClaimLease(ctx, *claim.Request, time.Second, rt.root.flow.RenewLease, func(ctx context.Context, s *claimSettlement) (flow.SettleReceipt, error) {
		return rt.agents.executeClaim(ctx, *claim.Request, b, s)
	})
	if err != nil || result.Artifacts["out"].ProducerRun != claim.Request.RunID {
		t.Fatal(result, err)
	}
	f.mu.Lock()
	calls := len(f.bodies)
	f.mu.Unlock()
	if calls != 2 {
		t.Fatal("unexpected sends", calls)
	}
	for _, table := range []string{"flow_runs", "studio_runs", "studio_loops"} {
		var count int
		if err := rt.database.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 2 {
			t.Fatal("replacement identity", table, count, err)
		}
	}
}
