package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestClaimReceiptsAndSingleExecutorLifetime(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	g := &b.Tasks[0].Workflow
	g.Requirements = nil
	g.Units[1].Inputs = nil
	g.Required = []WorkID{"n-a", "n-b"}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err = r.Initialize(ctx, RuntimePolicy{Now: func() time.Time { return now }}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	if err = r.Initialize(ctx, RuntimePolicy{}); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("double init %v", err)
	}
	req := assertClaimReceipts(t, r, b)
	changed, cancel, err := r.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	assertLeaseLiveness(t, r, req, &now)
	metadataSignal(t, changed, false)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	assertEpochReopen(t, path, req, now)
}

func assertClaimReceipts(t *testing.T, r Root, b GoalBundle) *ExecutionRequest {
	t.Helper()
	ctx := context.Background()
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "first", ReplayClass: ReplaySideEffectFree}
	first, err := r.Claim(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatalf("claim: %+v %v", first, err)
	}
	again, err := r.Claim(ctx, c)
	if err != nil || !again.Replayed || !reflect.DeepEqual(first.Request, again.Request) {
		t.Fatalf("replay: %+v %v", again, err)
	}
	c.ReplayClass = ReplayUnknown
	if _, err = r.Claim(ctx, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict %v", err)
	}
	c.CommandID = "second"
	second, err := r.Claim(ctx, c)
	if err != nil || second.Request == nil || second.Request.WorkUnit == first.Request.WorkUnit {
		t.Fatalf("second independent claim: %+v %v", second, err)
	}
	assertNoReadyReceipt(t, r, c)
	return first.Request
}

func assertNoReadyReceipt(t *testing.T, r Root, c ClaimCommand) {
	t.Helper()
	ctx := context.Background()
	c.CommandID = "full"
	full, err := r.Claim(ctx, c)
	if err != nil || full.Request != nil || full.Reason != "waiting_dependency" {
		t.Fatalf("full: %+v %v", full, err)
	}
	replay, err := r.Claim(ctx, c)
	if err != nil || !replay.Replayed || replay.Request != nil {
		t.Fatalf("no-ready replay: %+v %v", replay, err)
	}
}

func assertLeaseLiveness(t *testing.T, r Root, req *ExecutionRequest, now *time.Time) {
	t.Helper()
	ctx := context.Background()
	claim := ExecutionClaim{Project: req.Project, RunID: req.RunID}
	*now = now.Add(24 * time.Hour)
	if err := r.WithExecutionClaim(ctx, claim, func() error { return nil }); err != nil {
		t.Fatal("elapsed time revoked live executor", err)
	}
	foreign := claim
	foreign.Project = "foreign"
	if err := r.WithExecutionClaim(ctx, foreign, func() error { return nil }); !errors.Is(err, ErrStaleRun) {
		t.Fatal("foreign project gained authority", err)
	}
	missing := claim
	missing.RunID = "missing"
	if err := r.WithExecutionClaim(ctx, missing, func() error { return nil }); !errors.Is(err, ErrStaleRun) {
		t.Fatal("unknown execution gained authority", err)
	}
}

func assertEpochReopen(t *testing.T, path string, req *ExecutionRequest, now time.Time) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Now: func() time.Time { return now.Add(-24 * time.Hour) }}); err != nil {
		t.Fatal(err)
	}
	claim := ExecutionClaim{Project: req.Project, RunID: req.RunID}
	if err = r.WithExecutionClaim(ctx, claim, func() error { return nil }); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("reopened execution regained authority: %v", err)
	}
	c := ClaimCommand{Project: req.Project, Goal: req.Goal, CommandID: "first", ReplayClass: ReplaySideEffectFree}
	replay, err := r.Claim(ctx, c)
	if err != nil || !replay.Replayed || !reflect.DeepEqual(replay.Request, req) {
		t.Fatalf("reopen replay %+v %v", replay, err)
	}
}

func TestClaimRollbackAndPolicy(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	assertInvalidRuntimePolicies(t, r)
	if err = r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TRIGGER reject_claim BEFORE INSERT ON flow_receipts WHEN NEW.command_id='claim' BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"}
	if _, err = r.Claim(ctx, c); err == nil {
		t.Fatal("injected failure accepted")
	}
	for _, table := range []string{"flow_executions", "flow_execution_resources"} {
		var count int
		if err = db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial %s %d %v", table, count, err)
		}
	}
	var state string
	if err = db.QueryRow("SELECT state FROM flow_work_progress WHERE id='n-a'").Scan(&state); err != nil || state != "pending" {
		t.Fatalf("partial projection %s %v", state, err)
	}
	if len(r.store.runtime.liveExecutions) != 0 {
		t.Fatal("uncommitted executor acquired live occupancy")
	}
	if _, err = db.Exec("DROP TRIGGER reject_claim"); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Claim(ctx, c); err != nil {
		t.Fatal(err)
	}
}
