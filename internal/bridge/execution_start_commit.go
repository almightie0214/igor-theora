package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) resolveExecutionStartCommits(ctx context.Context, caller flow.ExecutionControlCaller, command flow.StartExecutionCommand) (map[flow.TaskID]string, error) {
	preview, err := s.rt.root.flow.PreviewExecutionStart(ctx, caller, flow.ExecutionStartPreviewRequest{Target: command.Target, Mode: command.Mode})
	if err != nil {
		return nil, err
	}
	if preview.Disposition != flow.StartAlreadyRunning && preview.Digest != command.PreviewDigest {
		return nil, flow.ErrExecutionStartStale
	}
	commits := make(map[flow.TaskID]string)
	if preview.Disposition == flow.StartAlreadyRunning || preview.Disposition == flow.StartEmpty || preview.Disposition == flow.StartCompleted {
		return commits, nil
	}
	for _, member := range preview.Members {
		repository, development := s.developmentRepository(member.Goal, member.Task)
		if !development {
			continue
		}
		var reference string
		for _, checkpoint := range command.Checkpoints {
			if checkpoint.Goal == member.Goal && checkpoint.Task == member.Task {
				reference = checkpoint.Reference
			}
		}
		if reference != "" {
			commits[member.Task], err = studio.ResolveWorkflowStartCommit(ctx, repository, reference)
		} else {
			target, ok := s.integrationTarget(member.Goal, member.Task)
			if !ok {
				return nil, flow.ErrDevelopmentContract
			}
			commits[member.Task], err = studio.ObserveIntegrationHead(ctx, target)
		}
		if err != nil {
			return nil, err
		}
	}
	return commits, nil
}
