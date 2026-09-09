package flow

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestProjectAdmissionExcludedFailureKeepsGoalNonterminal(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := scopeFixture().Bundle
	b.Tasks = b.Tasks[:2]
	b.Edges = []TaskEdge{{From: "a", To: "b", Kind: RequiresSuccess}}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	approveUntil(t, r, b, "only-a", "a")
	q := projectScopeClaim(t, r, b.Project, "claim-a")
	c := successResult(q)
	c.Class, c.Outcome, c.Outputs = "fatal_failure", "", nil
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	assertExcludedTasksPending(t, r, b.Project, []string{"b"})
	assertExcludedFailureAggregate(t, r, q)
}

func assertExcludedFailureAggregate(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	var task TaskState
	var node NodeState
	var goal GoalState
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id=?", q.Project, q.Task).Scan(&task); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow("SELECT state FROM flow_nodes WHERE project=? AND id='b'", q.Project).Scan(&node); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow("SELECT state FROM flow_goals WHERE project=? AND id=?", q.Project, q.Goal).Scan(&goal); err != nil {
		t.Fatal(err)
	}
	if task != TaskFailed || node != NodePending || goal != GoalParked {
		t.Fatalf("Task=%s excluded Node=%s Goal=%s", task, node, goal)
	}
	var raw []byte
	if err := r.store.db.QueryRow("SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND run_id=? AND command_id IS NULL", q.Project, q.Goal, q.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var event FrontierDecision
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event.Goal != goal || event.Tasks["b"] != TaskPending {
		t.Fatalf("event disagrees with stored projection: %+v", event)
	}
}
