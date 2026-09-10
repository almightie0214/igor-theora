//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestSessionRetryDeadlineSleepsAndRefills(t *testing.T) {
	f := newSessionFixture(t)
	b := prepareSessionRetry(t, f)
	f.reopen(t)
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: b.Project, CommandID: "ready-fixture", ExpectedRevision: 1, ExpectedScopeRevision: 1, Reason: "local fixture ready"}, nil)
	// Read-only receipt count verifies the host is not manufacturing admission
	// attempts while Flow's retry clock is pending. No direct SQL activation.
	time.Sleep(100 * time.Millisecond)
	var before, after int
	query := "SELECT count(*) FROM flow_events WHERE command_id LIKE 'dispatch-%'"
	if err := f.server.runtime.database.QueryRow(query).Scan(&before); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := f.server.runtime.database.QueryRow(query).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatal("idle admission busy-loop", before, after)
	}
	gate := f.waitGate(t)
	if gate.Run == "" {
		t.Fatal("retry deadline did not refill")
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Nodes["A-input"].RetryCount != 1 || state.Nodes["A-input"].RunState != "succeeded" {
		t.Fatal(state.Nodes)
	}
	t.Log("Flow retry deadline woke a sleeping session and admitted the new ready input once")
}

func prepareSessionRetry(t *testing.T, f *sessionFixture) flow.GoalBundle {
	t.Helper()
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err := openRuntime(context.Background(), f.config)
	if err != nil {
		t.Fatal(err)
	}
	b := f.bundle
	b.Tasks = b.Tasks[:1]
	b.Edges = nil
	b.Tasks[0].Graph.Nodes[0].Policy = &flow.RetryPolicy{Revision: 1, MaxRetries: 1, RetryDelay: 2 * time.Second, OnExhausted: flow.ExhaustedPark}
	if _, err = rt.root.flow.Publish(context.Background(), flow.PublishCommand{Project: b.Project, CommandID: "retry-publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	claim, err := rt.root.flow.Claim(context.Background(), flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "input-probe", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	c := fakeResult(*claim.Request)
	c.Class, c.EffectState, c.Outcome, c.Outputs = "retryable_failure", "settled", "", nil
	if _, err = rt.root.flow.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	caller := flow.ExecutionPolicyCaller{Project: b.Project, Principal: "operator", AuthorityRevision: "session", Operator: true, CrewCeiling: flow.ExecutionLimits{Concurrency: 2}, ProjectCeiling: flow.ExecutionLimits{Concurrency: 2}}
	if _, err = rt.root.flow.UpdateExecutionPolicy(context.Background(), caller, flow.UpdateExecutionPolicyCommand{Project: b.Project, CommandID: "session-policy", ExpectedRevision: 1, Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "session ceiling"}); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.flow.SetExecutionPaused(context.Background(), caller, flow.SetExecutionPausedCommand{Project: b.Project, CommandID: "install-fixture", ExpectedScopeRevision: 1, Paused: true, Reason: "attach local fixture before admission"}); err != nil {
		t.Fatal(err)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	return b
}
