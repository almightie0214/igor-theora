package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type publicationTarget func(flow.GoalID, flow.TaskID) (studio.IntegrationGitTarget, bool)

func (a *agentRuntime) reconcilePublications(ctx context.Context, project flow.ProjectKey, target publicationTarget) error {
	intents, err := a.root.flow.PendingIntegrationIntents(ctx, project)
	if err != nil {
		return err
	}
	for _, intent := range intents {
		configured, ok := target(intent.Request.Goal, intent.Request.Task)
		if !ok || configured.RepositoryRefKey != intent.Candidate.IntegrationGitTargetKey {
			continue
		}
		if _, err := a.confirmDevelopment(ctx, intent, configured); err != nil && !ownerOperationBlocked(err) {
			return err
		}
	}
	return nil
}
