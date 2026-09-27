package flow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func callSettlementFixture(t *testing.T) (Root, CallReservationReceipt) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatalf("claim %+v %v", claim, err)
	}
	route := CallRoute{"provider", "group", "account", "model"}
	if err = r.ConfigureCallRoute(ctx, route, CallLimits{2, 2, 2, 2}); err != nil {
		t.Fatal(err)
	}
	q := claim.Request
	got, err := r.ReserveCall(ctx, ReserveCallCommand{Project: b.Project, CommandID: "reserve", RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}, (ReserveCallCommand{Project: b.Project, CommandID: "reserve", RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}).ExecutionClaim())
	if err != nil {
		t.Fatal(err)
	}
	return r, got
}

func TestCallSettlementQuarantine(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	ctx := context.Background()
	c := SettleCallCommand{CommandID: "timeout", Reservation: reservation, Outcome: CallEffectUnknown, EvidenceRef: "journal/timeout"}
	got, err := r.SettleCall(ctx, c)
	if err != nil || got.State != CallQuarantined {
		t.Fatalf("quarantine %+v %v", got, err)
	}
	availability, err := r.CallAvailability(ctx, reservation.Binding.Route)
	if err != nil || availability.Quarantined != 1 {
		t.Fatalf("quarantined hold missing from availability: %+v %v", availability, err)
	}
	assertCallHolds(t, r, 4)
	c.CommandID = "late-end"
	c.Outcome = CallTerminated
	if _, err = r.SettleCall(ctx, c); !errors.Is(err, ErrCallSettlement) {
		t.Fatalf("untrusted release %v", err)
	}
	got, err = r.ReconcileCall(ctx, c)
	if err != nil || got.State != CallReleased {
		t.Fatalf("reconcile %+v %v", got, err)
	}
	assertCallHolds(t, r, 0)
	replay, err := r.ReconcileCall(ctx, c)
	if err != nil || !replay.Replayed {
		t.Fatalf("replay %+v %v", replay, err)
	}
	var slots int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_slots").Scan(&slots); err != nil || slots != 1 {
		t.Fatalf("NodeRun slot %d %v", slots, err)
	}
}

func TestCallSettlementExactBindingAndDuplicate(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	ctx := context.Background()
	c := SettleCallCommand{CommandID: "end", Reservation: reservation, Outcome: CallTerminated, EvidenceRef: "journal/end"}
	c.Reservation.Binding.ClaimToken = "stale"
	if _, err := r.SettleCall(ctx, c); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("stale %v", err)
	}
	assertCallHolds(t, r, 4)
	c.Reservation = reservation
	if _, err := r.SettleCall(ctx, c); err != nil {
		t.Fatal(err)
	}
	next := reservation.Binding
	next.CommandID, next.Invocation, next.Dispatch = "next", "next", "next"
	if _, err := r.ReserveCall(ctx, next, (next).ExecutionClaim()); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "duplicate-end"
	if _, err := r.SettleCall(ctx, c); err != nil {
		t.Fatal(err)
	}
	assertCallHolds(t, r, 4)
	c.EvidenceRef = "changed"
	if _, err := r.SettleCall(ctx, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("changed evidence %v", err)
	}
}

func TestCallSettlementRecoveryAndReopen(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	ctx := context.Background()
	// Force monotonic expiry without waiting; even side-effect-free Node policy
	// cannot prove an outstanding remote invocation has terminated.
	r.store.runtime.deadlines[reservation.Binding.RunID] = time.Now().Add(-time.Second)
	if err := r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	assertCallHolds(t, r, 4)
	var path, name string
	var seq int
	if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	r, err = Open(ctx, fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	assertCallHolds(t, r, 4)
	c := SettleCallCommand{CommandID: "recovered", Reservation: reservation, Outcome: CallTerminated, EvidenceRef: "remote/termination"}
	if _, err = r.SettleCall(ctx, c); err != nil {
		t.Fatal("original binding settlement", err)
	}
	assertCallHolds(t, r, 0)
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_slots WHERE run_id=?", reservation.Binding.RunID).Scan(&state); err != nil || state != "active" {
		t.Fatalf("independent NodeRun fence %s %v", state, err)
	}
}

func TestCallSettlementBlocksReplacement(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	ctx := context.Background()
	c := SettleCallCommand{CommandID: "lost", Reservation: reservation, Outcome: CallEffectUnknown, EvidenceRef: "journal/lost"}
	if _, err := r.SettleCall(ctx, c); err != nil {
		t.Fatal(err)
	}
	next := reservation.Binding
	next.CommandID, next.Invocation, next.Dispatch = "replacement", "replacement", "replacement"
	next.Route.Account = "other"
	if err := r.ConfigureCallRoute(ctx, next.Route, CallLimits{2, 2, 2, 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReserveCall(ctx, next, (next).ExecutionClaim()); !errors.Is(err, ErrCallSettlement) {
		t.Fatalf("replacement %v", err)
	}
	assertCallHolds(t, r, 4)
}

func TestCallSettlementNodeResultCannotReleaseInvocation(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	b := reservation.Binding
	c := SettleCommand{Project: b.Project, CommandID: "node-result", RunID: b.RunID, Epoch: b.Epoch, ClaimToken: b.ClaimToken, ResultID: "result", Class: "parked", EffectState: "settled", ReplayClass: ReplaySideEffectFree}
	if _, err := r.Settle(context.Background(), c); !errors.Is(err, ErrCallSettlement) {
		t.Fatalf("NodeRun bypass %v", err)
	}
	assertCallHolds(t, r, 4)
}

func TestCallSettlementConcurrentRelease(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	c := SettleCallCommand{CommandID: "end", Reservation: reservation, Outcome: CallNotDispatched, EvidenceRef: "journal/not-sent"}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, err := r.SettleCall(context.Background(), c); results <- err }()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	assertCallHolds(t, r, 0)
	var events int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_events WHERE command_id='end'").Scan(&events); err != nil || events != 1 {
		t.Fatalf("events %d %v", events, err)
	}
}

func assertCallHolds(t *testing.T, r Root, want int) {
	t.Helper()
	var got int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_call_holds").Scan(&got); err != nil || got != want {
		t.Fatalf("holds %d want %d: %v", got, want, err)
	}
}
