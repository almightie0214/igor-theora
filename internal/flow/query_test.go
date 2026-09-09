package flow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQueryRuntimeReadyAndActive(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	q, err := r.QueryRuntime(ctx, b.Project, b.ID)
	if err != nil || len(q.Frontier.Ready) != 1 {
		t.Fatalf("ready: %+v %v", q, err)
	}
	if _, err = r.QueryRuntime(ctx, "other", b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
	if err != nil {
		t.Fatal(err)
	}
	q, err = r.QueryRuntime(ctx, b.Project, b.ID)
	if err != nil || len(q.Frontier.Ready) != 0 || q.Observation.ActiveSlots != 1 || q.Snapshot.Nodes[claim.Request.Node].ActiveRun != claim.Request.RunID {
		t.Fatalf("active: %+v %v", q, err)
	}
	before := queryCounts(t, r)
	for i := 0; i < 5; i++ {
		if _, err = r.QueryRuntime(ctx, b.Project, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	if after := queryCounts(t, r); before != after {
		t.Fatalf("query mutated store: %v -> %v", before, after)
	}
}

func queryCounts(t *testing.T, r Root) [5]int {
	t.Helper()
	var counts [5]int
	for i, table := range []string{"flow_events", "flow_receipts", "flow_runs", "flow_slots", "flow_epochs"} {
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&counts[i]); err != nil {
			t.Fatal(err)
		}
	}
	return counts
}
