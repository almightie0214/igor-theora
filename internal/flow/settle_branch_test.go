package flow

import (
	"context"
	"testing"
)

func TestSettlementBranchCompletesTaskAndGoal(t *testing.T) {
	for _, outcome := range []string{"left", "right"} {
		t.Run(outcome, func(t *testing.T) { settleSelectedRequiredBranch(t, outcome) })
	}
}

func settleSelectedRequiredBranch(t *testing.T, outcome string) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	g := &b.Tasks[0].Workflow
	right := g.Units[1]
	right.ID = "n-right"
	right.Key = "right"
	right.Inputs = nil
	g.Units = append(g.Units, right)
	g.Requirements = append(g.Requirements, WorkDependency{From: "n-a", To: "n-b", Kind: OnOutcome, Outcome: "left"}, WorkDependency{From: "n-a", To: "n-right", Kind: OnOutcome, Outcome: "right"})
	g.Required = append(g.Required, right.ID)
	end := right
	end.ID = "n-end"
	end.Key = "end"
	b.Tasks = append(b.Tasks, Task{ID: "task-b", Key: "b", Objective: "dependent", Workflow: WorkflowSpecification{WorkflowRun: "graph-b", Units: []WorkUnit{end}, Required: []WorkID{end.ID}}})
	b.Edges = []TaskEdge{{From: "task-id", To: "task-b", Kind: RequiresSuccess}}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	selected, excluded := WorkID("n-b"), WorkID("n-right")
	if outcome == "right" {
		selected, excluded = excluded, selected
	}
	for i, id := range []WorkID{"n-a", selected, "n-end"} {
		command := string(rune('a' + i))
		claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim-" + command})
		if err != nil {
			t.Fatal(err)
		}
		if claim.Request == nil {
			t.Fatalf("expected %s: %+v", id, claim)
		}
		assertFixtureAuthoredWork(t, r, *claim.Request, id)
		c := successResult(*claim.Request)
		c.CommandID = "settle-" + command
		c.ResultID = "result-" + command
		c.Outcome = outcome
		if i > 0 {
			c.Outputs = nil
			c.Outcome = "done"
		}
		if _, err = r.Settle(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	assertSelectedBranchCompletion(t, r, excluded)
}

func assertSelectedBranchCompletion(t *testing.T, r Root, excluded WorkID) {
	t.Helper()
	for _, check := range []struct{ query, want string }{
		{"SELECT p.state FROM flow_work_progress p JOIN flow_current_workflows current ON current.project=p.project AND current.workflow_id=p.workflow_id JOIN flow_work_units u ON u.project=p.project AND u.workflow_id=p.workflow_id AND u.id=p.id WHERE json_extract(u.definition,'$.AuthoredWork')='" + string(excluded) + "'", "skipped"},
		{"SELECT state FROM flow_tasks WHERE id='task-id'", "succeeded"},
		{"SELECT state FROM flow_tasks WHERE id='task-b'", "succeeded"},
		{"SELECT state FROM flow_goals", "succeeded"},
	} {
		var got string
		if err := r.store.db.QueryRow(check.query).Scan(&got); err != nil || got != check.want {
			t.Fatalf("%s: %s %v", check.query, got, err)
		}
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_records").Scan(&count); err != nil || count != 3 {
		t.Fatalf("skip created Run: %d %v", count, err)
	}
}
