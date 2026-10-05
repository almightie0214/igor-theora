package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Resolve only configuration for an owner-selected original operation. Flow
// retains source authentication/eligibility and Studio retains effect decisions.
func (s *developmentSession) operationBinding(ctx context.Context, source flow.ExecutionOperationSource) (AgentBinding, error) {
	configured, err := s.operationTask(ctx, source.Request, source.Stage)
	if err != nil {
		return AgentBinding{}, err
	}
	b, ok := configured.Stages[source.Stage]
	if !ok || b.Development == nil || b.Development.GitRepository != source.Operation.Key {
		return AgentBinding{}, studio.ErrConflict
	}
	d := *b.Development
	d.Gate.GoExecutable = configured.GoExecutable
	b.Development = &d
	return b, nil
}

func (s *developmentSession) operationTask(ctx context.Context, q flow.ExecutionRequest, stage flow.DevelopmentStage) (DevelopmentTaskConfig, error) {
	bundle, err := s.rt.root.flow.QueryBundle(ctx, q.Project, q.Goal, 0)
	if err != nil {
		return DevelopmentTaskConfig{}, err
	}
	for _, task := range bundle.Tasks {
		if task.ID != q.Task {
			continue
		}
		task.Workflow.WorkflowRun = q.WorkflowRun
		configured, found, err := s.operationTaskConfig(bundle, task, stage, q.WorkUnit)
		if err != nil || found {
			return configured, err
		}
	}
	return DevelopmentTaskConfig{}, studio.ErrConflict
}

func (s *developmentSession) operationTaskConfig(bundle flow.GoalBundle, task flow.Task, stage flow.DevelopmentStage, work flow.WorkID) (DevelopmentTaskConfig, bool, error) {
	if p := s.config.API.Development; p != nil {
		if task.Workflow.Development == nil || task.Workflow.Development.IntegrationGitTargetKey != p.IntegrationGitTarget.RepositoryRefKey {
			return DevelopmentTaskConfig{}, false, nil
		}
		project := crew.ProjectKey(bundle.Project)
		config := DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, GoExecutable: p.GoExecutable, Stages: map[flow.DevelopmentStage]AgentBinding{stage: mainIntegrationBinding(projectStageBinding(project, p, stage), flow.WorkUsesMainIntegration(task.Workflow, work))}}
		config.Workflow = task.Workflow.WorkflowRun
		planned, err := planSessionTask(bundle.Project, config)
		return planned, true, err
	}
	for _, configured := range s.config.Tasks {
		if configured.Goal != bundle.ID || configured.Task != task.ID {
			continue
		}
		binding, ok := configured.Stages[stage]
		if !ok {
			return DevelopmentTaskConfig{}, false, nil
		}
		configured.Stages = map[flow.DevelopmentStage]AgentBinding{stage: mainIntegrationBinding(binding, flow.WorkUsesMainIntegration(task.Workflow, work))}
		configured.Workflow = task.Workflow.WorkflowRun
		planned, err := planSessionTask(bundle.Project, configured)
		return planned, true, err
	}
	return DevelopmentTaskConfig{}, false, nil
}
