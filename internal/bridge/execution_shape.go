package bridge

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// These independent facts describe execution, never the Task opened for detail.
type TaskExecutionShape struct {
	Selected, Active, Completed  bool
	Owner, Reason, WakeCondition string
	DetailsStatus                string
}

func (h *LocalAPI) addExecutionShapes(ctx context.Context, rt *bridgeRuntime, out *ExecutionControlProjection, snapshot flow.ExecutionTargetsQuery, states map[flow.ScopeTaskRef]flow.TaskState) error {
	paths, err := rt.root.flow.QueryTaskCompletionPaths(ctx, out.Project)
	if err != nil {
		return err
	}
	maestro := rt.agents.queryMaestro(ctx, out.Project, [32]byte{})
	for i := range out.Targets {
		control := &out.Targets[i]
		if control.Target.Kind != flow.TargetTask {
			continue
		}
		ref := flow.ScopeTaskRef{Goal: control.Target.Goal, Task: control.Target.Task}
		shape := taskExecutionShape(*control, states[ref], snapshot)
		for _, path := range paths {
			if path.Path.Ref == ref {
				applyCompletionShape(&shape, path, maestro)
			}
		}
		control.Shape = &shape
	}
	return nil
}

func taskExecutionShape(control ExecutionTargetControl, state flow.TaskState, snapshot flow.ExecutionTargetsQuery) TaskExecutionShape {
	ref := flow.ScopeTaskRef{Goal: control.Target.Goal, Task: control.Target.Task}
	shape := TaskExecutionShape{Selected: slices.Contains(snapshot.Scope.Members, ref), Completed: state == flow.TaskSucceeded, Owner: "flow", DetailsStatus: "ok"}
	shape.Active = slices.ContainsFunc(snapshot.ExistingRuns, func(run flow.ScopeExistingRun) bool { return run.Ref == ref && run.State == "running" })
	switch {
	case shape.Completed:
		shape.Reason = "completed"
	case control.Intent.State == "stopped" || control.Intent.State == "blocked":
		shape.Reason, shape.WakeCondition = "execution_held", "explicit scoped Start"
	case shape.Active:
		shape.Reason = "execution_active"
	case snapshot.Control.Paused:
		shape.Reason, shape.WakeCondition = "execution_paused", "Project admission resumes"
	case shape.Selected:
		shape.Reason, shape.WakeCondition = "scheduler_admission", "Flow execution observation changes"
	default:
		shape.Reason = "not_selected"
	}
	return shape
}

func applyCompletionShape(shape *TaskExecutionShape, path flow.TaskCompletionObservation, maestro ProjectionPart[[]MaestroObservation]) {
	if !shape.Selected || shape.Reason != "scheduler_admission" {
		return
	}
	shape.Reason = path.Reason
	if path.Kind != flow.CompletionRecovery {
		return
	}
	shape.Owner, shape.DetailsStatus = "maestro", maestro.Status
	shape.WakeCondition = "completion recovery owner evidence changes"
	if maestro.Status != "ok" || maestro.Stale || maestro.Data == nil {
		return
	}
	for _, observation := range *maestro.Data {
		if observation.Kind == "task_completion" && observation.Identity == path.Path.Reference && observation.Goal == path.Path.Ref.Goal && observation.Task == path.Path.Ref.Task && (observation.State == "waiting" || observation.State == "completion_recovery") {
			shape.Owner, shape.Reason = boundedText(observation.NextOwner, 200), boundedText(observation.DecisionReason, 400)
			shape.WakeCondition = boundedText(observation.WakeCondition, 400)
		}
	}
}
