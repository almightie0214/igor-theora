package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestScopedDispatchStopCancelsExactAndLateRegistration(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	rt, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	bundle := dispatchCancellationBundle()
	if _, err = rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: bundle.Project, CommandID: "publish-cancel", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, bundle.Project)
	first := claimDispatchCancellationTask(t, rt.root.flow, "claim-a")
	second := claimDispatchCancellationTask(t, rt.root.flow, "claim-b")
	if first.Task == second.Task {
		t.Fatal("fixture did not claim independent Tasks")
	}

	firstCtx, firstDone, err := rt.agents.registerDispatch(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	defer firstDone()
	secondCtx, secondDone, err := rt.agents.registerDispatch(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}
	defer secondDone()

	caller := flow.ExecutionPolicyCaller{Project: first.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
	_, err = rt.root.flow.StopExecution(t.Context(), caller, flow.StopExecutionCommand{
		Target:    flow.ExecutionTarget{Project: first.Project, Goal: first.Goal, Task: first.Task},
		CommandID: "stop-a", Reason: "test exact cancellation",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertContextCanceled(t, firstCtx)
	select {
	case <-secondCtx.Done():
		t.Fatal("sibling dispatch was cancelled")
	default:
	}

	lateCtx, lateDone, err := rt.agents.registerDispatch(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	assertContextCanceled(t, lateCtx)
	lateDone()

	target := flow.ExecutionTarget{Project: first.Project, Goal: first.Goal, Task: first.Task}
	preview, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: target, Mode: flow.StartExact})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.root.flow.StartExecution(t.Context(), caller, flow.StartExecutionCommand{
		Target: target, CommandID: "restart-a", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration,
		ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "test explicit restart",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	afterStartCtx, afterStartDone, err := rt.agents.registerDispatch(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	defer afterStartDone()
	assertContextCanceled(t, afterStartCtx)
}

func TestOldStopSignalCannotCancelTakeoverToken(t *testing.T) {
	rt := &agentRuntime{dispatches: make(map[flow.ExecutionDispatch]context.CancelFunc)}
	old := flow.ExecutionRequest{Project: "project", Goal: "goal", Task: "task", RunID: "run", Epoch: 1, ClaimToken: "old"}
	current := old
	current.Epoch, current.ClaimToken = 2, "current"
	oldCtx, oldDone := rt.trackDispatch(t.Context(), old)
	defer oldDone()
	currentCtx, currentDone := rt.trackDispatch(t.Context(), current)
	defer currentDone()

	rt.cancelStopped(flow.ExecutionStopEvent{Dispatches: []flow.ExecutionDispatch{flow.DispatchIdentity(old)}})
	assertContextCanceled(t, oldCtx)
	select {
	case <-currentCtx.Done():
		t.Fatal("old stop signal cancelled the takeover token")
	default:
	}
}

func assertContextCanceled(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
	default:
		t.Fatal("dispatch context remains live")
	}
}

func claimDispatchCancellationTask(t *testing.T, root flow.Root, command string) flow.ExecutionRequest {
	t.Helper()
	receipt, err := root.ClaimProject(t.Context(), flow.ProjectClaimCommand{Project: "project", CommandID: command})
	if err != nil || receipt.Request == nil {
		t.Fatal(receipt, err)
	}
	return *receipt.Request
}

func dispatchCancellationBundle() flow.GoalBundle {
	policy := &flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
	task := func(id string) flow.Task {
		node := flow.Node{ID: flow.NodeID("node-" + id), Key: flow.NodeKey("node-" + id), ExecutorKey: "test", Outcomes: []string{"done"}, Policy: policy}
		return flow.Task{ID: flow.TaskID(id), Key: flow.TaskKey(id), Objective: id, Graph: flow.ExecutionGraph{Revision: flow.GraphRevision{ID: flow.GraphID("graph-" + id), Revision: 1}, Nodes: []flow.Node{node}, CompletionNodes: []flow.NodeID{node.ID}}}
	}
	return flow.GoalBundle{Project: "project", ID: "goal", Key: "goal", Objective: "cancel one Task", Graph: flow.GraphRevision{ID: "tasks", Revision: 1}, Tasks: []flow.Task{task("a"), task("b")}}
}
