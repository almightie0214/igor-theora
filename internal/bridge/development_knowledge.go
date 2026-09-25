package bridge

import (
	"context"
	"encoding/hex"
	"encoding/json"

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
				Project: string(project), Command: "knowledge-deny-" + item.Identity, Kind: "knowledge", Lineage: item.CandidateID, Revision: item.CandidateDigest, AuthorityEpoch: item.Generation,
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
			item, err = a.reauthorizeProjectKnowledge(ctx, project, item)
			if err != nil {
				return err
			}
			available := item.State == "published"
			command := studio.ProjectSourceCommand{
				Project: string(project), Command: "knowledge-index-" + item.CandidateID + "-" + item.State + "-" + hex.EncodeToString(item.CandidateDigest[:]),
				Kind: "knowledge", Lineage: item.CandidateID, Revision: item.CandidateDigest, Available: available, AuthorityEpoch: item.Generation,
			}
			if available {
				var receipt studio.LearningCandidateReceipt
				if err = json.Unmarshal(item.Candidate, &receipt); err != nil {
					return err
				}
				command.Projection, err = studio.EncodeLearningCandidateProjection(receipt)
				if err != nil {
					return err
				}
				command.Title = receipt.Candidate.Lesson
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

func (a *agentRuntime) reauthorizeProjectKnowledge(ctx context.Context, project flow.ProjectKey, item flow.ProjectKnowledge) (flow.ProjectKnowledge, error) {
	if item.State != "published" {
		return item, nil
	}
	current, err := a.store.LearningCandidatePublicationAuthorized(ctx, item.CandidateID)
	if err != nil || current {
		return item, err
	}
	commandID := "knowledge-evidence-revoke-" + item.CandidateID + "-" + hex.EncodeToString(item.EvidenceDigest[:])
	if _, err = a.store.ProjectSource(ctx, studio.ProjectSourceCommand{
		Project: string(project), Command: "knowledge-evidence-deny-" + item.CandidateID + "-" + hex.EncodeToString(item.EvidenceDigest[:]),
		Kind: "knowledge", Lineage: item.CandidateID, Revision: item.CandidateDigest, AuthorityEpoch: item.Generation + 1,
	}); err != nil {
		return item, err
	}
	if _, err = a.root.flow.RevokeKnowledgeEvidence(ctx, flow.KnowledgeEvidenceRevokeCommand{Project: project, CommandID: commandID, CandidateID: item.CandidateID, ExpectedGeneration: item.Generation, EvidenceDigest: item.EvidenceDigest}); err != nil {
		return item, err
	}
	item.Generation++
	item.State = "revoked"
	return item, nil
}
