package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// PublishAdmittedIntegration consumes a fresh Flow response, not a queried or
// replayed intent. The caller must never copy/persist MutationAllowed as authority.
// The target is resolved from operator-pinned Studio configuration, not Task text.
// Result/error must be retained for reconciliation; this does not settle a Run,
// complete a Task, release its reservation or admit dependent work.
func PublishAdmittedIntegration(ctx context.Context, admission *flow.IntegrationAdmission, repository string, target studio.IntegrationGitTarget, authority func(context.Context) error) (studio.IntegrationPublishEvidence, error) {
	if admission == nil || !admission.MutationAllowed {
		return studio.IntegrationPublishEvidence{}, errors.New("fresh Flow integration admission required; reconcile existing intent")
	}
	// Consume before any I/O, including failed validation. A caller retries only
	// reconciliation, never this mutation with the old admission response.
	admission.MutationAllowed = false
	i := admission.Intent
	q, candidate := i.Request, i.Candidate
	if i.State != "unknown" || q.Integration == nil {
		return studio.IntegrationPublishEvidence{}, flow.ErrStaleRun
	}
	if i.Reservation != q.Integration.Identity || !q.Integration.Reserved || candidate.IntegrationGitTargetKey != q.Integration.IntegrationGitTargetKey || candidate.IntegrationBranchRef != target.BranchRef {
		return studio.IntegrationPublishEvidence{}, flow.ErrStaleRun
	}
	binding := candidate.Binding
	a := studio.PublishIntegrationAdmission{
		MutationAllowed: true, Intent: i.Identity, Reservation: i.Reservation, IntegrationGitTargetKey: candidate.IntegrationGitTargetKey,
		Origin:    studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken},
		Candidate: studio.CandidateReference{Object: binding.Candidate.Object, Digest: binding.Candidate.Digest},
		Head:      binding.Head, Commit: binding.Commit, Tree: binding.Tree,
		ImplementationCommit: candidate.ImplementationCommit, PrepareRun: candidate.PrepareRun,
	}
	if authority == nil {
		return studio.IntegrationPublishEvidence{}, errors.New("current publication operation authority required")
	}
	return studio.ExecuteIntegration(ctx, studio.PublishIntegrationCommand{SourceGitRepository: repository, IntegrationGitTarget: target, Admission: a, ValidateAuthority: authority})
}
