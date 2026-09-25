package bridge

import (
	"context"
	"encoding/hex"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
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
			_, err = a.store.ProjectSource(ctx, studio.ProjectSourceCommand{
				Project: string(project), Command: "knowledge-deny-" + item.Identity, Kind: "knowledge", Lineage: item.CandidateID, Revision: item.CandidateDigest,
			})
			if err != nil {
				return err
			}
			_, err = a.root.flow.RevokeKnowledge(ctx, flow.KnowledgeRevokeCommand{Project: project, CommandID: command, Pending: item})
		}
		if err != nil {
			return err
		}
	}
	return a.syncProjectKnowledge(ctx, project)
}

func (a *agentRuntime) syncProjectKnowledge(ctx context.Context, project flow.ProjectKey) error {
	for after := ""; ; {
		page, err := a.root.flow.QueryProjectKnowledge(ctx, project, after, 100)
		if err != nil {
			return err
		}
		for _, item := range page {
			available := item.State == "published"
			command := studio.ProjectSourceCommand{
				Project: string(project), Command: "knowledge-index-" + item.CandidateID + "-" + item.State + "-" + hex.EncodeToString(item.CandidateDigest[:]),
				Kind: "knowledge", Lineage: item.CandidateID, Revision: item.CandidateDigest, Available: available,
			}
			if available {
				command.Title = item.CandidateID
				command.Metadata = map[string]string{"candidate_id": item.CandidateID}
				command.Projection = item.Candidate
				command.ProjectReadable = true
			}
			if _, err = a.store.ProjectSource(ctx, command); err != nil {
				return err
			}
		}
		if len(page) < 100 {
			return nil
		}
		after = page[len(page)-1].CandidateID
	}
}
