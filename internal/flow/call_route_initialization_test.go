package flow

import (
	"context"
	"testing"
)

func TestEnsureCallRoutePreservesExistingCapacityAndHolds(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	ctx := context.Background()
	route := reservation.Binding.Route
	before, err := r.CallAvailability(ctx, route)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.EnsureCallRoute(ctx, route, CallLimits{8, 8, 8, 8}); err != nil {
		t.Fatal(err)
	}
	after, err := r.CallAvailability(ctx, route)
	if err != nil || after != before {
		t.Fatal("initialization changed configured limits or occupied capacity", before, after, err)
	}
	assertCallHolds(t, r, 4)
	next := route
	next.Model = "new-model"
	if err := r.EnsureCallRoute(ctx, next, CallLimits{8, 8, 8, 3}); err != nil {
		t.Fatal(err)
	}
	available, err := r.CallAvailability(ctx, next)
	if err != nil || available.Capacity != before.Capacity || available.Used != before.Used {
		t.Fatal("new model overwrote shared account capacity", available, err)
	}
	assertCallHolds(t, r, 4)
}
