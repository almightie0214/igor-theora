package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

// Registration preview uses the same fresh Task path/resource composition as
// execution. Once execution has history, the runtime graph remains the source;
// this narrow registration view must not substitute fresh paths for retained work.
func (h *LocalAPI) authoringProjection(ctx context.Context, owner flow.Root, c localQuery) (flow.ExecutionScopePreview, error) {
	runtime, err := owner.QueryRuntime(ctx, c.Project, c.Goal)
	if err != nil {
		return flow.ExecutionScopePreview{}, err
	}
	for _, unit := range runtime.Units {
		if unit.LatestRun != "" {
			return flow.ExecutionScopePreview{}, flow.ErrIdentityConflict
		}
	}
	bundle := runtime.Snapshot.Bundle
	resources, err := h.authoringFreshResources(bundle)
	if err != nil {
		return flow.ExecutionScopePreview{}, err
	}
	return owner.PreviewExecutionScope(ctx, flow.ScopePreviewRequest{Project: c.Project, Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeGoals, Goals: []flow.GoalID{c.Goal}}, Resources: map[flow.GoalID]map[flow.WorkID]flow.ExecutionResources{c.Goal: resources}})
}

func (h *LocalAPI) authoringFreshResources(bundle flow.GoalBundle) (map[flow.WorkID]flow.ExecutionResources, error) {
	if h.config.Development == nil || bundle.AuthoringOrigin == nil {
		return nil, flow.ErrIdentityConflict
	}
	resources := map[flow.WorkID]flow.ExecutionResources{}
	for _, task := range bundle.Tasks {
		if task.Workflow.Development == nil {
			return nil, flow.ErrDevelopmentContract
		}
		config := DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, Stages: map[flow.DevelopmentStage]AgentBinding{}}
		for _, unit := range task.Workflow.Development.Units {
			config.Stages[unit.Stage] = projectStageBinding(crew.ProjectKey(bundle.Project), h.config.Development, unit.Stage)
		}
		planned, err := planSessionTask(bundle.Project, config)
		if err != nil {
			return nil, err
		}
		for _, unit := range task.Workflow.Units {
			if unit.ExecutorKey == "development.input" {
				resources[unit.ID] = flow.ExecutionResources{}
			}
		}
		for _, unit := range task.Workflow.Development.Units {
			resources[unit.ID] = sessionResources(planned.Stages[unit.Stage])
		}
	}
	return resources, nil
}
