//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProductionCapacityWaitResumesSameNodeAndAgentRun(t *testing.T) {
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
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	port := selectionReservationPort(rt.root.flow)
	port.Availability = func(context.Context, studio.SelectionRoute) (studio.SelectionCapacity, error) {
		return studio.SelectionCapacity{Available: false, Capacity: 2}, nil
	}
	rt.agents.executor = studio.NewAgentExecutor(rt.agents.store, port)
	publishProductionNodes(t, rt)
	cancelled, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := rt.agents.DispatchNext(cancelled, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "wait"}, binding)
		done <- err
	}()
	run := awaitQuotaWait(t, rt)
	cancel()
	if err := <-done; !errors.Is(err, studio.ErrRunWaiting) {
		t.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	verifyProductionWaitResume(t, rt, binding, run, f)
}
func verifyProductionWaitResume(t *testing.T, rt *bridgeRuntime, b AgentBinding, run string, f *productionWireFixture) {
	t.Helper()
	ctx := context.Background()
	claim, err := rt.root.flow.ClaimProject(ctx, flow.ProjectClaimCommand{Project: "project", CommandID: "resume"})
	if err != nil || claim.Request == nil || claim.Request.RunID != run {
		t.Fatal(claim, err)
	}
	result, err := withAgentClaimLease(ctx, *claim.Request, time.Second, rt.root.flow.RenewLease, func(ctx context.Context, s *claimSettlement) (flow.SettleReceipt, error) {
		return rt.agents.executeClaim(ctx, *claim.Request, b, s)
	})
	if err != nil || result.Artifacts["out"].ProducerRun != run {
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
		if err := rt.database.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 1 {
			t.Fatal("replacement identity", table, count, err)
		}
	}
}
