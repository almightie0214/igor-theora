package flow

import (
	"context"
	"errors"
	"testing"
)

func TestCallRouteGlobalLimitsAndReopen(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	route := CallRoute{Provider: "p", Group: "g", Account: "a", Model: "m"}
	limits := CallLimits{Provider: 3, Group: 1, Account: 1, Model: 3}
	if err = r.ConfigureCallRoute(ctx, route, limits); err != nil {
		t.Fatal(err)
	}
	alias := route
	alias.Account = "alias"
	if err = r.ConfigureCallRoute(ctx, alias, limits); err != nil {
		t.Fatal(err)
	}
	bad := limits
	bad.Group = 2
	if err = r.ConfigureCallRoute(ctx, alias, bad); !errors.Is(err, ErrCallRoute) {
		t.Fatalf("limit bypass %v", err)
	}
	// A late dimension failure must roll back earlier resource inserts.
	other := CallRoute{Provider: "other", Group: "g", Account: "a", Model: "m"}
	bad = limits
	bad.Model = 0
	if err = r.ConfigureCallRoute(ctx, other, bad); !errors.Is(err, ErrCallRoute) {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM flow_call_resources").Scan(&count); err != nil || count != 5 {
		t.Fatalf("resources %d %v", count, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = fileDatabase(t, path)
	reopened, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.ConfigureCallRoute(ctx, route, limits); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT count(*) FROM flow_call_resources").Scan(&count); err != nil || count != 5 {
		t.Fatalf("reopened resources %d %v", count, err)
	}
}
