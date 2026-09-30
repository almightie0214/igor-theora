package flow

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestQueryRuntimeSettlementSnapshot(t *testing.T) {
	for _, class := range []string{"success", "parked", "effect_unknown", "retryable_failure"} {
		t.Run(class, func(t *testing.T) {
			r, request := settlementFixture(t)
			ctx := context.Background()
			c := successResult(request)
			c.Class = class
			if class != "success" {
				c.Outputs = nil
			}
			c.ReplayClass = ReplaySideEffectFree
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := r.Settle(ctx, c); err != nil {
					t.Error(err)
				}
			}()
			for i := 0; i < 10; i++ {
				q, err := r.QueryRuntime(ctx, request.Project, request.Goal)
				if err != nil {
					t.Error(err)
					break
				}
				assertQuerySettlement(t, q, request, class)
			}
			wg.Wait()
			q, err := r.QueryRuntime(ctx, request.Project, request.Goal)
			if err != nil {
				t.Fatal(err)
			}
			assertQueryOwned(t, r, q, request, class)
		})
	}
}

func TestQueryRuntimeRetryReopen(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, RetryDelay: time.Second, OnExhausted: ExhaustedPark}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	policy := RuntimePolicy{LeaseDuration: time.Minute, Now: func() time.Time { return now }}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	c, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: ReplaySideEffectFree})
	if err != nil {
		t.Fatal(err)
	}
	result := successResult(*c.Request)
	result.Class = "retryable_failure"
	result.Outputs = nil
	result.ReplayClass = ReplaySideEffectFree
	if _, err = r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	check := func(ready bool) {
		t.Helper()
		before := queryCounts(t, r)
		q, err := r.QueryRuntime(ctx, b.Project, b.ID)
		if err != nil || (len(q.Frontier.Ready) > 0) != ready || q.Units[c.Request.WorkUnit].RetryCount != 1 || queryCounts(t, r) != before {
			t.Fatalf("retry query: %+v %v", q, err)
		}
	}
	check(false)
	now = now.Add(time.Second / 2)
	check(false)
	now = now.Add(time.Second / 2)
	check(true)
	r.Shutdown()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(ctx, fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	check(false)
	now = now.Add(time.Second)
	check(true)
}

func TestQueryRuntimeCurrentRevision(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "p1", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	old := b.Tasks[0].Workflow.Units[0].ID
	b.Graph.Revision = 2
	b.Tasks[0].Workflow.WorkflowRun = "exec-replacement"
	b.Tasks[0].Workflow.Units[0].ID = "replacement"
	b.Tasks[0].Workflow.Requirements[0].From = "replacement"
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "p2", ExpectedCurrentRevision: 1, Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	q, err := r.QueryRuntime(ctx, b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := q.Snapshot.Units[old]; exists || q.Snapshot.Bundle.Graph.Revision != 2 || len(q.Frontier.Ready) != 1 || q.Frontier.Ready[0].WorkUnit != "replacement" {
		t.Fatal(q)
	}
}

func assertQuerySettlement(t *testing.T, q RuntimeQuery, request ExecutionRequest, class string) {
	t.Helper()
	n := q.Snapshot.Units[request.WorkUnit]
	e := q.Units[request.WorkUnit]
	if n.State == WorkRunning {
		if n.ActiveRun != request.RunID || e.RunState != "running" || e.SlotState != "active" || len(n.Outputs) != 0 {
			t.Errorf("mixed running snapshot: %+v %+v", n, e)
		}
	} else if class == "success" {
		if n.State != WorkSucceeded || n.AcceptedRun != request.RunID || len(n.Outputs) == 0 || e.SlotState != "" {
			t.Errorf("mixed settled snapshot: %+v %+v", n, e)
		}
	}
}

func assertQueryOwned(t *testing.T, r Root, q RuntimeQuery, request ExecutionRequest, class string) {
	t.Helper()
	ctx := context.Background()
	n := q.Snapshot.Units[request.WorkUnit]
	if class == "parked" && (n.State != WorkParked || q.Units[request.WorkUnit].SlotState != "") {
		t.Fatal(q)
	}
	if class == "effect_unknown" && (n.State != WorkParked || q.Units[request.WorkUnit].SlotState != "quarantined") {
		t.Fatal(q)
	}
	before := queryCounts(t, r)
	again, err := r.QueryRuntime(ctx, request.Project, request.Goal)
	if err != nil || !reflect.DeepEqual(q, again) || queryCounts(t, r) != before {
		t.Fatalf("non-repeatable query: %v", err)
	}
	q.Snapshot.Units[request.WorkUnit] = WorkSnapshot{}
	q.Tasks[request.Task] = TaskFailed
	q.Units[request.WorkUnit] = WorkRuntimeEvidence{}
	fresh, err := r.QueryRuntime(ctx, request.Project, request.Goal)
	if err != nil || !reflect.DeepEqual(again, fresh) {
		t.Fatalf("borrowed result: %v", err)
	}
}
