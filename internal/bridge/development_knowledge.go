package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func (a *agentRuntime) reconcileKnowledge(ctx context.Context, project flow.ProjectKey) error {
	pending, err := a.root.flow.PendingKnowledgeReconciliations(ctx, project)
	if err != nil {
		return err
	}
	for _, item := range pending {
		command := "knowledge-reconcile-" + item.Identity
		if item.Decision == flow.LearningAccepted {
			_, err = a.root.flow.PublishKnowledge(ctx, flow.KnowledgePublishCommand{Project: project, CommandID: command, Pending: item})
		} else {
			_, err = a.root.flow.RevokeKnowledge(ctx, flow.KnowledgeRevokeCommand{Project: project, CommandID: command, Pending: item})
		}
		if err != nil {
			return err
		}
	}
	return nil
}
