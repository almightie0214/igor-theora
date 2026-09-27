package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestTaskExecutionShapeSeparatesMembershipActivityAndCompletion(t *testing.T) {
	ref := flow.ScopeTaskRef{Goal: "goal", Task: "task"}
	snapshot := flow.ExecutionTargetsQuery{Scope: flow.ExecutionScopeReceipt{Members: []flow.ScopeTaskRef{ref}}}
	control := ExecutionTargetControl{Target: flow.ExecutionTarget{Kind: flow.TargetTask, Goal: ref.Goal, Task: ref.Task}}
	shape := taskExecutionShape(control, flow.TaskParked, snapshot)
	if !shape.Selected || shape.Active || shape.Completed || shape.Reason != "scheduler_admission" {
		t.Fatal("selection fabricated activity", shape)
	}
	snapshot.ExistingRuns = []flow.ScopeExistingRun{{Ref: ref, Run: "live", State: "running"}}
	shape = taskExecutionShape(control, flow.TaskActive, snapshot)
	if !shape.Selected || !shape.Active || shape.Completed {
		t.Fatal("live selected Task lost independent facts", shape)
	}
	snapshot.ExistingRuns = []flow.ScopeExistingRun{{Ref: ref, Run: "unknown-effect", State: "parked", SlotState: "quarantined"}}
	if got := taskExecutionShape(control, flow.TaskParked, snapshot); got.Active {
		t.Fatal("quarantined effect became activity", got)
	}
	snapshot.ExistingRuns = nil
	shape = taskExecutionShape(control, flow.TaskSucceeded, snapshot)
	if !shape.Selected || shape.Active || !shape.Completed {
		t.Fatal("completion rewrote selection", shape)
	}
	control.Intent.State = "stopped"
	shape = taskExecutionShape(control, flow.TaskParked, snapshot)
	if shape.Reason != "execution_held" || !shape.Selected {
		t.Fatal("hold hid preserved range", shape)
	}
	snapshot.Control.Paused = true
	control.Intent.State = "started"
	if got := taskExecutionShape(control, flow.TaskParked, snapshot); got.Reason != "execution_paused" {
		t.Fatal("pause hidden", got)
	}
}

func TestTaskExecutionShapeUsesExactCurrentRecoveryPath(t *testing.T) {
	path := flow.TaskCompletionObservation{Path: flow.TaskCompletionPath{Ref: flow.ScopeTaskRef{Goal: "goal", Task: "task"}, Reference: "current"}, Kind: flow.CompletionRecovery, Reason: "completion_source_required"}
	observations := []MaestroObservation{
		{Kind: "task_completion", Identity: "old", Goal: "goal", Task: "task", State: "waiting", NextOwner: "wrong"},
		{Kind: "task_completion", Identity: "current", Goal: "goal", Task: "task", State: "waiting", NextOwner: "studio", DecisionReason: "authority_required", WakeCondition: "approved authority changes"},
	}
	part := ProjectionPart[[]MaestroObservation]{Status: "ok", Data: &observations}
	shape := TaskExecutionShape{Selected: true, Reason: "scheduler_admission"}
	applyCompletionShape(&shape, path, part)
	if shape.Owner != "studio" || shape.Reason != "authority_required" || shape.WakeCondition != "approved authority changes" {
		t.Fatal("lost current owner wait", shape)
	}
	for _, reason := range []string{"execution_active", "execution_held", "execution_paused", "completed"} {
		shape = TaskExecutionShape{Selected: true, Reason: reason}
		applyCompletionShape(&shape, path, part)
		if shape.Reason != reason {
			t.Fatal("old incident overrode current execution", shape)
		}
	}
	shape = TaskExecutionShape{Selected: true, Reason: "scheduler_admission"}
	applyCompletionShape(&shape, path, ProjectionPart[[]MaestroObservation]{Status: "unavailable"})
	if shape.Active || shape.Owner != "maestro" || shape.DetailsStatus != "unavailable" {
		t.Fatal("unavailable recovery fabricated progress", shape)
	}
}
