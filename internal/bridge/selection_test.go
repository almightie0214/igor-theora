package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSelectionReservationPortUsesFlowCapacityAndReplay(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	root := rt.root.flow
	harnessPublish(t, root)
	q := harnessClaim(t, root, "claim")
	route := studio.SelectionRoute{Provider: "openai", Group: "group", Account: "account", Model: "gpt-4.1-2025-04-14"}
	if err = root.ConfigureCallRoute(ctx, flow.CallRoute(route), flow.CallLimits{Provider: 2, Group: 1, Account: 2, Model: 2}); err != nil {
		t.Fatal(err)
	}
	port := selectionReservationPort(root)
	available, err := port.Availability(ctx, route)
	if err != nil || !available.Available || available.Capacity != 2 || available.Used != 0 {
		t.Fatalf("capacity: %+v %v", available, err)
	}
	b := studio.CallBinding{Project: string(q.Project), CommandID: "selection-1", RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch, AgentRun: "agent-run", Invocation: "invocation", Dispatch: "dispatch", Route: route}
	first, err := port.Reserve(ctx, b, fixtureStudioClaim(b))
	if err != nil || first.ReservationID == "" || first.Binding != b {
		t.Fatalf("reserve: %+v %v", first, err)
	}
	replay, err := port.Reserve(ctx, b, fixtureStudioClaim(b))
	if err != nil || replay != first {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	assertSelectionCapacityWait(t, port, b)
	assertHTTPReservationFence(t, root, first)
}

func assertHTTPReservationFence(t *testing.T, root flow.Root, reservation studio.ReservationResult) {
	t.Helper()
	ctx := context.Background()
	port := agentDispatchPort(root)
	if err := port.Validate(ctx, reservation, fixtureStudioClaim(reservation.Binding)); err != nil {
		t.Fatal(err)
	}
	forged := reservation
	forged.Binding.ClaimToken = "stale"
	if err := port.Validate(ctx, forged, fixtureStudioClaim(forged.Binding)); err == nil {
		t.Fatal("forged reservation dispatched")
	}
	evidence := studio.DispatchEvidence{OAuth: &studio.OAuthDispatchEvidence{Result: studio.InvocationResult{Terminal: studio.InvocationTerminal{Effect: "ended"}}}}
	if err := settleFixtureDispatch(ctx, port, reservation, evidence); err != nil {
		t.Fatal(err)
	}
	if err := settleFixtureDispatch(ctx, port, reservation, evidence); err != nil {
		t.Fatal("duplicate settlement", err)
	}
	if err := port.Validate(ctx, reservation, fixtureStudioClaim(reservation.Binding)); err == nil {
		t.Fatal("released reservation dispatched")
	}
}

func assertSelectionCapacityWait(t *testing.T, port studio.ReservationPort, b studio.CallBinding) {
	t.Helper()
	ctx := context.Background()
	available, err := port.Availability(ctx, b.Route)
	if err != nil || available.Available || available.Used != 1 {
		t.Fatalf("shared group: %+v %v", available, err)
	}
	b.CommandID = "selection-2"
	b.Invocation = "invocation-2"
	b.Dispatch = "dispatch-2"
	wait, err := port.Reserve(ctx, b, fixtureStudioClaim(b))
	if err != nil || wait.ReservationID != "" || wait.Reason != "capacity_wait" {
		t.Fatalf("wait: %+v %v", wait, err)
	}
}

func settleFixtureDispatch(ctx context.Context, port studio.DispatchPort, r studio.ReservationResult, e studio.DispatchEvidence) error {
	_, err := port.ApplyAction(ctx, studio.SettlementAction{ID: "http-settle-" + r.Binding.Dispatch, RecordID: "response", Reservation: r, Outcome: string(dispatchOutcome(e)), EvidenceRef: "studio-dispatch:" + r.Binding.Dispatch})
	return err
}

func fixtureStudioClaim(b studio.CallBinding) studio.CallExecutionClaim {
	return studio.CallExecutionClaim{Project: b.Project, RunID: b.RunID, Epoch: b.Epoch, ClaimToken: b.ClaimToken}
}
