package flow

import (
	"context"
	"encoding/json"
	"reflect"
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
	assertExcludedFailureProgress(t, r, q)
	r = reopenScopeStore(t, r)
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	assertExcludedFailureProgress(t, r, q)
}

func assertExcludedFailureProgress(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	counts, rows := queryCounts(t, r), policyOwnedRows(t, r)
	runtime, err := r.QueryRuntime(ctx, q.Project, q.Goal)
	if err != nil {
		t.Fatal(err)
	}
	execution, err := r.QueryExecution(ctx, q.Project, q.Goal, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	progress, err := r.QueryExecutionScopeProgress(ctx, q.Project)
	if err != nil {
		t.Fatal(err)
	}
	assertExcludedFailureQueries(t, q, runtime, execution, progress)
	if counts != queryCounts(t, r) || !reflect.DeepEqual(rows, policyOwnedRows(t, r)) {
		t.Fatal("queries changed durable rows")
	}
	assertExcludedTasksPending(t, r, q.Project, []string{"b"})
	assertExcludedFailureAggregate(t, r, q)
}

func assertExcludedFailureQueries(t *testing.T, q ExecutionRequest, runtime RuntimeQuery, execution ExecutionQuery, progress ExecutionScopeProgress) {
	t.Helper()
	wantGoals := []ScopeGoalProgress{{Goal: q.Goal, State: GoalParked, RemainingTasks: 2, ExcludedRemainingTasks: 1}}
	if runtime.Goal != GoalParked || execution.Runtime.Goal != runtime.Goal || !reflect.DeepEqual(progress.Goals, wantGoals) {
		t.Fatalf("Goal lifecycle: runtime=%s execution=%s progress=%+v", runtime.Goal, execution.Runtime.Goal, progress.Goals)
	}
	for _, observed := range []RuntimeQuery{runtime, execution.Runtime} {
		if observed.Tasks["b"] != TaskPending || observed.Snapshot.Nodes["b"].State != NodePending {
			t.Fatal("query changed excluded lifecycle")
		}
	}
	if progress.Complete || !reflect.DeepEqual(progress.Remaining, []ScopeTaskRef{{Goal: q.Goal, Task: q.Task}}) {
		t.Fatalf("invalid remaining work: %+v", progress)
	}
	if len(execution.Runs) != 1 || execution.Runs[0].Run != q.RunID || execution.Runs[0].State != "failed" {
		t.Fatal("lost settled Run", execution.Runs)
	}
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
