package bridge

import (
	"context"
	"fmt"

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
	configured, err := s.gateRecoveryTask(ctx, q)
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
	ref, err := studio.ConfirmStructuralGateStopped(ctx, scratch, b.Development.GitRepository, *preparation.Candidate)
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

func (s *developmentSession) gateRecoveryTask(ctx context.Context, q flow.ExecutionRequest) (DevelopmentTaskConfig, error) {
	bundle, err := s.rt.root.flow.QueryBundle(ctx, q.Project, q.Goal, 0)
	if err != nil {
		return DevelopmentTaskConfig{}, err
	}
	for _, task := range bundle.Tasks {
		if task.ID != q.Task {
			continue
		}
		configured, found, err := s.bundleTaskConfig(ctx, bundle, task)
		if err != nil {
			return configured, err
		}
		if found {
			return configured, nil
		}
	}
	return DevelopmentTaskConfig{}, studio.ErrConflict
}
