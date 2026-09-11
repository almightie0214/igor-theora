package flow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestCallReservationAtomicGlobal(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 4, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	route := CallRoute{Provider: "provider", Group: "quota", Account: "account", Model: "model"}
	if err = r.ConfigureCallRoute(ctx, route, CallLimits{Provider: 4, Group: 1, Account: 2, Model: 4}); err != nil {
		t.Fatal(err)
	}
	commands := make([]ReserveCallCommand, 2)
	for i, project := range []ProjectKey{"project-a", "project-b"} {
		b := validBundle()
		b.Project = project
		if _, err = r.Publish(ctx, PublishCommand{Project: project, CommandID: "publish", Bundle: b}); err != nil {
			t.Fatal(err)
		}
		approveClaimFixture(t, r, project)
		got, e := r.Claim(ctx, ClaimCommand{Project: project, Goal: b.ID, CommandID: "claim"})
		if e != nil || got.Request == nil {
			t.Fatalf("claim %v %v", got, e)
		}
		q := got.Request
		commands[i] = ReserveCallCommand{Project: project, CommandID: "reserve", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: string(project), Invocation: string(project), Dispatch: string(project), Route: route}
	}
	var wg sync.WaitGroup
	results := make([]CallReservationReceipt, 2)
	errs := make([]error, 2)
	for i := range commands {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = r.ReserveCall(ctx, commands[i], (commands[i]).ExecutionClaim())
		}(i)
	}
	wg.Wait()
	assertCallCompetition(t, r, commands, results, errs)
	assertCallAliasWait(t, r, commands[0], route)
	assertCallRejections(t, r, commands[0])
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = fileDatabase(t, path)
	r, err = Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	assertCallCompetition(t, r, commands, results, errs)
	var count int
	if err = db.QueryRow("SELECT count(*) FROM flow_call_holds").Scan(&count); err != nil || count != 4 {
		t.Fatalf("reopen holds %d %v", count, err)
	}
}

func assertCallCompetition(t *testing.T, r Root, commands []ReserveCallCommand, results []CallReservationReceipt, errs []error) {
	t.Helper()
	ctx := context.Background()
	winners := 0
	for i, got := range results {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if got.ReservationID != "" {
			winners++
		} else if got.Reason != "capacity_wait" {
			t.Fatalf("receipt %+v", got)
		}
		replay, e := r.ReserveCall(ctx, commands[i], (commands[i]).ExecutionClaim())
		if e != nil || !replay.Replayed || replay.ReservationID != got.ReservationID {
			t.Fatalf("replay %+v %v", replay, e)
		}
	}
	if winners != 1 {
		t.Fatalf("winners %d", winners)
	}
}

func assertCallRejections(t *testing.T, r Root, original ReserveCallCommand) {
	t.Helper()
	ctx := context.Background()
	var err error
	c := original
	c.Route.Account = "unregistered"
	c.CommandID = "unknown-route"
	if _, err = r.ReserveCall(ctx, c, (c).ExecutionClaim()); !errors.Is(err, ErrCallRoute) {
		t.Fatalf("unknown route %v", err)
	}
	c = original
	c.CommandID = "stale"
	c.ClaimToken = "stale"
	if _, err = r.ReserveCall(ctx, c, (c).ExecutionClaim()); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("stale %v", err)
	}
}

func assertCallAliasWait(t *testing.T, r Root, c ReserveCallCommand, route CallRoute) {
	t.Helper()
	ctx := context.Background()
	route.Account = "alias"
	if err := r.ConfigureCallRoute(ctx, route, CallLimits{Provider: 4, Group: 1, Account: 2, Model: 4}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "alias"
	c.Invocation = "alias"
	c.Dispatch = "alias"
	c.Route = route
	got, err := r.ReserveCall(ctx, c, (c).ExecutionClaim())
	if err != nil || got.Reason != "capacity_wait" || got.ReservationID != "" {
		t.Fatalf("alias bypass %+v %v", got, err)
	}
}
