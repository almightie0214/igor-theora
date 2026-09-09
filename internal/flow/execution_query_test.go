package flow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestExecutionQuerySnapshotHistoryAndCursor(t *testing.T) {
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
	first, err := r.QueryExecution(ctx, b.Project, b.ID, 0, 1)
	if err != nil || len(first.Events) != 1 || len(first.Runs) != 0 {
		t.Fatalf("first: %+v %v", first, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
	if err != nil {
		t.Fatal(err)
	}
	before := queryCounts(t, r)
	next, err := r.QueryExecution(ctx, b.Project, b.ID, first.Next, 500)
	if err != nil || len(next.Runs) != 1 || next.Runs[0].Run != claim.Request.RunID || next.Revision == first.Revision {
		t.Fatalf("next: %+v %v", next, err)
	}
	assertExecutionReservation(t, next)

	assertExecutionCursor(t, r, b, first.Next, next)
	raw, _ := json.Marshal(next)
	if strings.Contains(string(raw), claim.Request.ClaimToken) {
		t.Fatal("claim authority exposed")
	}
	if before != queryCounts(t, r) {
		t.Fatal("projection mutated lifecycle")
	}
}

func assertExecutionReservation(t *testing.T, next ExecutionQuery) {
	t.Helper()
	if next.Runtime.Observation.ActiveSlots != 1 || next.Runs[0].SlotState != "active" {
		t.Fatal("lost reservation", next)
	}
}

func assertExecutionCursor(t *testing.T, r Root, b GoalBundle, after int64, next ExecutionQuery) {
	t.Helper()
	ctx := context.Background()
	replay, err := r.QueryExecution(ctx, b.Project, b.ID, after, 500)
	if err != nil || replay.Next != next.Next || replay.Revision != next.Revision {
		t.Fatalf("unstable replay: %+v %v", replay, err)
	}
	caught, err := r.QueryExecution(ctx, b.Project, b.ID, next.Next, 500)
	if err != nil || len(caught.Events) != 0 || caught.Revision != next.Revision {
		t.Fatal("acknowledged event replay", caught, err)
	}
	reset, err := r.QueryExecution(ctx, b.Project, b.ID, next.HighWater+100, 500)
	if err != nil || !reset.Reset || len(reset.Events) == 0 {
		t.Fatal("future cursor", reset, err)
	}
	if _, err := r.QueryExecution(ctx, "other", b.ID, 0, 10); err == nil {
		t.Fatal("cross Project query succeeded")
	}
}
