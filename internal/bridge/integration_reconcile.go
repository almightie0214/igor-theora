package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// ReconcileIntegrationIntent consumes QueryIntegrationIntent or a replay receipt,
// never fresh mutation authority. Trusted composition resolves the same pinned
// target used at dispatch. No current Run is substituted for the original Run,
// and returned evidence does not write Flow settlement/completion or release locks.
func ReconcileIntegrationIntent(ctx context.Context, i flow.IntegrationIntent, target studio.IntegrationGitTarget) (studio.IntegrationPublishEvidence, error) {
	q, candidate := i.Request, i.Candidate
	if i.State != "unknown" || q.Integration == nil {
		return studio.IntegrationPublishEvidence{}, flow.ErrStaleRun
	}
	if i.Reservation != q.Integration.Identity || candidate.IntegrationGitTargetKey != q.Integration.IntegrationGitTargetKey || candidate.IntegrationGitTargetKey != target.RepositoryRefKey || candidate.IntegrationBranchRef != target.BranchRef {
		return studio.IntegrationPublishEvidence{}, flow.ErrStaleRun
	}
	b := candidate.Binding
	intent := studio.IntegrationRefIntent{
		Identity: i.Identity, Reservation: i.Reservation,
		Origin:                  studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken},
		IntegrationGitTargetKey: candidate.IntegrationGitTargetKey, IntegrationBranchRef: candidate.IntegrationBranchRef, Head: b.Head, Commit: b.Commit, Tree: b.Tree,
	}
	return studio.ReconcileIntegration(ctx, studio.ReconcileIntegrationCommand{IntegrationGitTarget: target, Intent: intent})
}
