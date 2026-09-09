package flow

import (
	"context"
	"testing"
	"time"
)

func TestQueryRuntimeProjectIsolationAndCompletion(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	for _, project := range []ProjectKey{b.Project, "other"} {
		copy := b
		copy.Project = project
		if _, err = r.Publish(ctx, PublishCommand{Project: project, CommandID: "publish", Bundle: copy}); err != nil {
			t.Fatal(err)
		}
	}
	policy := RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	completeQueryGoal(t, r, b)
	assertQueryComplete(t, r, b)
	other, err := r.QueryRuntime(ctx, "other", b.ID)
	if err != nil || len(other.Frontier.Ready) != 1 {
		t.Fatalf("other project: %+v %v", other, err)
	}
	for _, n := range other.Snapshot.Nodes {
		if n.HasHistory || len(n.Outputs) != 0 {
			t.Fatal("cross-project evidence", n)
		}
	}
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
	assertQueryComplete(t, r, b)
}

func assertQueryComplete(t *testing.T, r Root, b GoalBundle) {
	t.Helper()
	before := queryCounts(t, r)
	q, err := r.QueryRuntime(context.Background(), b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if q.Goal != GoalSucceeded || q.Frontier.Goal != GoalSucceeded || len(q.Frontier.Ready) != 0 || q.Tasks[b.Tasks[0].ID] != TaskSucceeded {
		t.Fatal(q)
	}
	if queryCounts(t, r) != before {
		t.Fatal("completion query wrote records")
	}
}

func completeQueryGoal(t *testing.T, r Root, b GoalBundle) {
	t.Helper()
	ctx := context.Background()
	for i, id := range []string{"first", "second"} {
		q, err := r.QueryRuntime(ctx, b.Project, b.ID)
		if err != nil || len(q.Frontier.Ready) != 1 {
			t.Fatalf("ready: %+v %v", q, err)
		}
		claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: id})
		if err != nil {
			t.Fatal(err)
		}
		if claim.Request.Node != q.Frontier.Ready[0].Node {
			t.Fatal("query and claim order differ")
		}
		if i == 1 {
			for _, binding := range claim.Request.Inputs {
				if binding.Project != b.Project {
					t.Fatal(binding)
				}
			}
		}
		result := successResult(*claim.Request)
		result.CommandID = "settle-" + id
		result.ResultID = "result-" + id
		if i == 1 {
			result.Outcome = "done"
			result.Outputs = nil
		}
		if _, err = r.Settle(ctx, result); err != nil {
			t.Fatal(err)
		}
	}
}
