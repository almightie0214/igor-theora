package studio

import "context"

// ExecuteIntegration stages objects before the one-shot mutation. A head change
// during staging is not a publication attempt: this executor has not called the
// ref writer. Once PublishIntegration starts, only its evidence decides effects.
func ExecuteIntegration(ctx context.Context, c PublishIntegrationCommand) (IntegrationPublishEvidence, error) {
	a := c.Admission
	out := IntegrationPublishEvidence{Intent: a.Intent, Reservation: a.Reservation, Origin: a.Origin, Target: c.Target, ExpectedHead: a.Head, Commit: a.Commit, Tree: a.Tree, Outcome: "rejected", EffectState: "not_started"}
	if !a.MutationAllowed || a.Target != c.Target.Key {
		return out, ErrConflict
	}
	candidate, err := ReadCandidate(ctx, c.Repository, a.Candidate)
	if err != nil {
		return out, err
	}
	if err = validateIntegrationCandidateLocation(ctx, c.Repository, c.Target, candidate); err != nil {
		return out, err
	}
	if err = validatePublishCandidate(ctx, c, candidate); err != nil {
		return out, err
	}
	if err = StageIntegrationCandidate(ctx, StageIntegrationCommand{Repository: c.Repository, Target: c.Target, Candidate: a.Candidate}); err != nil {
		head, observeErr := ObserveIntegrationHead(ctx, c.Target)
		if observeErr == nil && head != a.Head {
			out.Outcome, out.ObservedHead = "head_changed", head
		}
		return out, err
	}
	return PublishIntegration(ctx, c)
}
