package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestTaskExecutionShapeSeparatesMembershipActivityAndCompletion(t *testing.T) {
	ref := flow.ScopeTaskRef{Goal: "goal", Task: "task"}
	snapshot := flow.ExecutionTargetsQuery{Scope: flow.ExecutionScopeReceipt{Members: []flow.ScopeTaskRef{ref}}}
	control := ExecutionTargetControl{Target: flow.ExecutionTarget{Kind: flow.TargetTask, Goal: ref.Goal, Task: ref.Task}}
	shape := taskExecutionShape(control, flow.TaskRegistered, snapshot)
	if !shape.Selected || shape.Lifecycle != flow.TaskRegistered || shape.Reason != "execution_preparing" {
		t.Fatal("selection fabricated activity", shape)
	}
	shape = taskExecutionShape(control, flow.TaskRunning, snapshot)
	if !shape.Selected || shape.Lifecycle != flow.TaskRunning {
		t.Fatal("live selected Task lost independent facts", shape)
	}
	shape = taskExecutionShape(control, flow.TaskCompleted, snapshot)
	if !shape.Selected || shape.Lifecycle != flow.TaskCompleted {
		t.Fatal("completion rewrote selection", shape)
	}
}
