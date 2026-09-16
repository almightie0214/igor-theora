package bridge

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionGateRecoveryCommand struct {
	Project flow.ProjectKey
	Run     string
}

func (s *developmentSession) confirmGateStopped(ctx context.Context, c sessionGateRecoveryCommand) error {
	source, err := s.rt.root.flow.ReadGateRecoverySource(ctx, c.Project, c.Run)
	if err != nil {
		return err
	}
	q := source.Request
	configured, err := s.recoveryTask(ctx, q, flow.DevelopmentGate)
	if err != nil {
		return err
	}
	b, ok := configured.Stages[flow.DevelopmentGate]
	if !ok || b.Development == nil {
		return studio.ErrConflict
	}
	var preparation PreparationArtifact
	if err = developmentInput(source.Material, "preparation", &preparation); err != nil {
		return err
	}
	if preparation.Candidate == nil || preparation.Conflict != nil {
		return studio.ErrConflict
	}
	scratch, err := studio.PlanScratch(b.Execution.Scratch, q.RunID)
	if err != nil {
		return err
	}
	ref, err := studio.ConfirmStructuralGateStopped(ctx, scratch, b.Development.GitRepository, studio.CandidateReference(*preparation.Candidate))
	if err != nil {
		return err
	}
	gate, err := studio.ReadStructuralGate(ref)
	if err != nil {
		return err
	}
	if gate.Approval.Payload.Project != string(c.Project) || gate.Command.GoExecutable != configured.GoExecutable {
		return studio.ErrConflict
	}
	return s.rt.root.flow.ConfirmGateStopped(ctx, flow.ConfirmGateStoppedCommand{Project: c.Project, CommandID: fmt.Sprintf("gate-stopped-%x", ref.Digest), Run: c.Run, ResultDigest: source.ResultDigest, Gate: flow.ReviewGateReference(ref), Candidate: flow.ReviewCandidateReference(*preparation.Candidate), Resources: sessionResources(b)})
}

func (s *developmentSession) recoveryTask(ctx context.Context, q flow.ExecutionRequest, stage flow.DevelopmentStage) (DevelopmentTaskConfig, error) {
	bundle, err := s.rt.root.flow.QueryBundle(ctx, q.Project, q.Goal, 0)
	if err != nil {
		return DevelopmentTaskConfig{}, err
	}
	for _, task := range bundle.Tasks {
		if task.ID != q.Task {
			continue
		}
		configured, found, err := s.recoveryTaskConfig(bundle, task, stage)
		if err != nil {
			return configured, err
		}
		if found {
			return configured, nil
		}
	}
	return DevelopmentTaskConfig{}, studio.ErrConflict
}

func (s *developmentSession) recoveryTaskConfig(bundle flow.GoalBundle, task flow.Task, stage flow.DevelopmentStage) (DevelopmentTaskConfig, bool, error) {
	if p := s.config.API.Development; p != nil {
		if task.Graph.Development == nil || task.Graph.Development.IntegrationGitTargetKey != p.IntegrationGitTarget.RepositoryRefKey {
			return DevelopmentTaskConfig{}, false, nil
		}
		project := crew.ProjectKey(bundle.Project)
		config := DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, GoExecutable: p.GoExecutable, Stages: map[flow.DevelopmentStage]AgentBinding{
			stage: projectStageBinding(project, p, stage),
		}}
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
		configured.Stages = map[flow.DevelopmentStage]AgentBinding{stage: binding}
		planned, err := planSessionTask(bundle.Project, configured)
		return planned, true, err
	}
	return DevelopmentTaskConfig{}, false, nil
}
