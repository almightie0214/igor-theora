package bridge

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// The executor exists only in tests and derives evidence from fixed inputs.
func fakeResult(q flow.ExecutionRequest) flow.SettleCommand {
	c := flow.SettleCommand{Project: q.Project, CommandID: "settle-" + q.RunID, ResultID: "result-" + q.RunID, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Class: "success", Outcome: "done", EffectState: "settled", ReplayClass: flow.ReplaySideEffectFree}
	if q.Node == "produce" {
		p := []byte("left")
		c.Outputs = []flow.ArtifactOutput{{Port: "out", Type: "text", Version: 1, Payload: p, Digest: sha256.Sum256(p)}}
	}
	if q.Node == "decide" {
		c.Outcome = "right"
		if q.Inputs["in"].Type == "text" && q.Inputs["in"].Version == 1 {
			c.Outcome = "left"
		}
	}
	return c
}

func harnessBundle() flow.GoalBundle {
	policy := &flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
	node := func(id string) flow.Node {
		return flow.Node{ID: flow.NodeID(id), Key: flow.NodeKey(id), ExecutorKey: "test-script", Outcomes: []string{"done"}, Policy: policy}
	}
	produce, decide := node("produce"), node("decide")
	produce.Outputs = []flow.Port{{Name: "out", Type: "text", Version: 1}}
	decide.Inputs = []flow.Port{{Name: "in", Type: "text", Version: 1}}
	decide.Outcomes = []string{"left", "right"}
	return flow.GoalBundle{Project: "project", ID: "goal", Key: "goal", Objective: "scripted graph", Graph: flow.GraphRevision{ID: "tasks", Revision: 1, SchemaVersion: 1},
		Tasks: []flow.Task{
			{ID: "A", Key: "a", Objective: "branch", Graph: flow.ExecutionGraph{Revision: flow.GraphRevision{ID: "graph-a", Revision: 1, SchemaVersion: 1},
				Nodes: []flow.Node{produce, decide, node("left"), node("right")},
				Edges: []flow.Edge{{From: "produce", To: "decide", Kind: flow.Consumes, Output: "out", Input: "in"}, {From: "decide", To: "left", Kind: flow.OnOutcome, Outcome: "left"}, {From: "decide", To: "right", Kind: flow.OnOutcome, Outcome: "right"}}, CompletionNodes: []flow.NodeID{"left", "right"}}},
			{ID: "B", Key: "b", Objective: "dependent", Graph: flow.ExecutionGraph{Revision: flow.GraphRevision{ID: "graph-b", Revision: 1, SchemaVersion: 1}, Nodes: []flow.Node{node("finish")}, CompletionNodes: []flow.NodeID{"finish"}}},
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
