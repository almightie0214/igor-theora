package studio

import "context"

// ExecuteIntegration stages objects before the one-shot mutation. A head change
// during staging is not a publication attempt: this executor has not called the
// ref writer. Once PublishIntegration starts, only its evidence decides effects.
func ExecuteIntegration(ctx context.Context, c PublishIntegrationCommand) (IntegrationPublishEvidence, error) {
	a := c.Admission
	out := IntegrationPublishEvidence{Intent: a.Intent, Reservation: a.Reservation, Origin: a.Origin, IntegrationGitTarget: c.IntegrationGitTarget, ExpectedHead: a.Head, Commit: a.Commit, Tree: a.Tree, Outcome: "rejected", EffectState: "not_started"}
	if !a.MutationAllowed || a.IntegrationGitTargetKey != c.IntegrationGitTarget.RepositoryRefKey {
		return out, ErrConflict
	}
	candidate, err := ReadCandidate(ctx, c.SourceGitRepository, a.Candidate)
	if err != nil {
		return out, err
	}
	if err = validateIntegrationCandidateLocation(ctx, c.SourceGitRepository, c.IntegrationGitTarget, candidate); err != nil {
		return out, err
	}
	if err = validatePublishCandidate(ctx, c, candidate); err != nil {
		return out, err
	}
	if err = StageIntegrationCandidate(ctx, StageIntegrationCommand{SourceGitRepository: c.SourceGitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Candidate: a.Candidate}); err != nil {
		head, observeErr := ObserveIntegrationHead(ctx, c.IntegrationGitTarget)
		if observeErr == nil && head != a.Head {
			out.Outcome, out.ObservedHead = "head_changed", head
		}
		return out, err
	}
	return PublishIntegration(ctx, c)
}
