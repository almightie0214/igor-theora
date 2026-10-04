package bridge

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// The executor exists only in tests and derives evidence from fixed inputs.
func fakeResult(q flow.ExecutionRequest) flow.SettleCommand {
	c := flow.SettleCommand{Project: q.Project, CommandID: "settle-" + q.RunID, ResultID: "result-" + q.RunID, RunID: q.RunID, Class: "success", Outcome: "done", EffectState: "settled", ReplayClass: flow.ReplaySideEffectFree}
	if q.WorkUnit == "produce" || q.SessionPurpose == "produce" {
		p := []byte("left")
		c.Outputs = []flow.ArtifactOutput{{Port: "out", Type: "text", Payload: p, Digest: sha256.Sum256(p)}}
	}
	if q.WorkUnit == "decide" || q.SessionPurpose == "decide" {
		c.Outcome = "right"
		if q.Inputs["in"].Type == "text" {
			c.Outcome = "left"
		}
	}
	return c
}

func harnessBundle() flow.GoalBundle {
	policy := &flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
	node := func(id string) flow.WorkUnit {
		return flow.WorkUnit{ID: flow.WorkID(id), Key: flow.WorkKey(id), ExecutorKey: "test-script", SessionPurpose: id, ContextKey: id, Outcomes: []string{"done"}, Policy: policy}
	}
	produce, decide := node("produce"), node("decide")
	produce.Outputs = []flow.Port{{Name: "out", Type: "text"}}
	decide.Inputs = []flow.Port{{Name: "in", Type: "text"}}
	decide.Outcomes = []string{"left", "right"}
	return flow.GoalBundle{Project: "project", ID: "goal", Key: "goal", Objective: "scripted graph", Graph: flow.GraphRevision{ID: "tasks", Revision: 1},
		Tasks: []flow.Task{
			{ID: "A", Key: "a", Objective: "branch", Workflow: flow.WorkflowSpecification{Units: []flow.WorkUnit{produce, decide, node("left"), node("right")},
				Requirements: []flow.WorkDependency{{From: "produce", To: "decide", Kind: flow.Consumes, Output: "out", Input: "in"}, {From: "decide", To: "left", Kind: flow.OnOutcome, Outcome: "left"}, {From: "decide", To: "right", Kind: flow.OnOutcome, Outcome: "right"}}, Required: []flow.WorkID{"left", "right"}}},
			{ID: "B", Key: "b", Objective: "dependent", Workflow: flow.WorkflowSpecification{Units: []flow.WorkUnit{node("finish")}, Required: []flow.WorkID{"finish"}}},
		}, Edges: []flow.TaskEdge{{From: "A", To: "B", Kind: flow.RequiresSuccess}}}
}

func harnessPublish(t *testing.T, r flow.Root) flow.PublishReceipt {
	t.Helper()
	b := harnessBundle()
	receipt, err := r.Publish(context.Background(), flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b})
	if err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, r, b.Project)
	return receipt
}

func harnessClaim(t *testing.T, r flow.Root, id string) flow.ExecutionRequest {
	t.Helper()
	receipt, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: id, ReplayClass: flow.ReplaySideEffectFree})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Request == nil {
		state, queryErr := r.QueryRuntime(t.Context(), "project", "goal")
		t.Logf("claim %s: tasks=%v units=%+v frontier=%+v query_error=%v", id, state.Tasks, state.Snapshot.Units, state.Frontier, queryErr)
		t.Fatalf("no request: %+v", receipt)
	}
	return *receipt.Request
}

func harnessSettle(t *testing.T, r flow.Root, q flow.ExecutionRequest) flow.SettleReceipt {
	t.Helper()
	receipt, err := r.Settle(context.Background(), fakeResult(q))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestConditionalRequiredBranchPreservesJoin(t *testing.T) {
	for selected, excluded := range map[string]string{"left": "right", "right": "left"} {
		t.Run(selected, func(t *testing.T) {
			rt, err := openRuntime(t.Context(), resolvedTestConfig(t, t.TempDir()))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { rt.Close() })
			r := rt.root.flow
			harnessPublish(t, r)
			producer := harnessClaim(t, r, "branch-producer")
			harnessSettle(t, r, producer)
			decision := harnessClaim(t, r, "branch-decision")
			if decision.Inputs["in"].ProducerRun != producer.RunID {
				t.Fatal("branch lost exact accepted producer", decision)
			}
			result := fakeResult(decision)
			result.Outcome = selected
			if _, err := r.Settle(t.Context(), result); err != nil {
				t.Fatal(err)
			}
			leaf := harnessClaim(t, r, "branch-leaf")
			if leaf.SessionPurpose != selected {
				t.Fatal("unselected branch obtained execution", leaf)
			}
			harnessSettle(t, r, leaf)
			assertConditionalBranchCompletion(t, r, excluded)
		})
	}
}

func assertConditionalBranchCompletion(t *testing.T, r flow.Root, excluded string) {
	t.Helper()
	state, err := r.QueryRuntime(t.Context(), "project", "goal")
	if err != nil || state.Snapshot.Units[harnessWorkID(t, r, "A", flow.WorkID(excluded))].State != flow.WorkSkipped || state.Units[harnessWorkID(t, r, "A", flow.WorkID(excluded))].LatestRun != "" {
		t.Fatal("unselected branch was executed or accepted", state.Units[harnessWorkID(t, r, "A", flow.WorkID(excluded))], err)
	}
	dependent := harnessClaim(t, r, "branch-dependent")
	if dependent.Task != "B" {
		t.Fatal("required selected result failed to release dependent Task", dependent)
	}
	harnessSettle(t, r, dependent)
	state, err = r.QueryRuntime(t.Context(), "project", "goal")
	if err != nil || state.Tasks["A"] != flow.TaskSucceeded || state.Tasks["B"] != flow.TaskSucceeded {
		t.Fatal("conditional required join did not complete", state.Tasks, err)
	}
}

func harnessWorkID(t *testing.T, r flow.Root, task flow.TaskID, authored flow.WorkID) flow.WorkID {
	t.Helper()
	state, err := r.QueryRuntime(t.Context(), "project", "goal")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range state.Snapshot.Bundle.Tasks {
		if item.ID != task {
			continue
		}
		for _, unit := range item.Workflow.Units {
			if unit.AuthoredWork == authored {
				return unit.ID
			}
		}
	}
	t.Fatalf("current WorkUnit not found: task=%s authored=%s", task, authored)
	return ""
}
