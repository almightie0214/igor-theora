package bridge

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// These independent facts describe execution, never the Task opened for detail.
type TaskExecutionShape struct {
	Selected                     bool
	Lifecycle                    flow.TaskLifecycle
	Owner, Reason, WakeCondition string
	DetailsStatus                string
}

func (h *LocalAPI) addExecutionShapes(_ context.Context, _ *bridgeRuntime, out *ExecutionControlProjection, snapshot flow.ExecutionTargetsQuery) error {
	for i := range out.Targets {
		control := &out.Targets[i]
		if control.Target.Kind != flow.TargetTask {
			continue
		}
		ref := flow.ScopeTaskRef{Goal: control.Target.Goal, Task: control.Target.Task}
		shape := taskExecutionShape(*control, snapshot.Lifecycles[ref], snapshot)
		control.Shape = &shape
	}
	return nil
}

func taskExecutionShape(control ExecutionTargetControl, lifecycle flow.TaskLifecycle, snapshot flow.ExecutionTargetsQuery) TaskExecutionShape {
	ref := flow.ScopeTaskRef{Goal: control.Target.Goal, Task: control.Target.Task}
	shape := TaskExecutionShape{Selected: slices.Contains(snapshot.Scope.Members, ref), Lifecycle: lifecycle, Owner: "flow", DetailsStatus: "ok"}
	if control.Current != nil && control.Current.Diagnostic != "" {
		shape.DetailsStatus = control.Current.Diagnostic
	}
	switch {
	case lifecycle == flow.TaskCompleted:
		shape.Reason = "completed"
	case lifecycle == flow.TaskRunning:
		shape.Reason = "execution_active"
	case shape.Selected:
		shape.Reason, shape.WakeCondition = "execution_preparing", "current execution claim or termination"
	default:
		shape.Reason, shape.WakeCondition = "registered", "explicit Start"
	}
	return shape
}
