package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// IntegrationConflictCommand preserves a reconciliation observation as conflict
// evidence. It never rewrites that observation as original NotStarted evidence.
func IntegrationConflictCommand(commandID string, i flow.IntegrationIntent, e studio.IntegrationPublishEvidence) (flow.ConfirmIntegrationCommand, error) {
	if e.Outcome != "ref_conflict" || e.EffectState != "unknown" || e.RefConfirmed || e.ObservedHead == i.Candidate.Binding.Head || e.ObservedHead == i.Candidate.Binding.Commit {
		return flow.ConfirmIntegrationCommand{}, flow.ErrIntegrationReconciliationRequired
	}
	return integrationObservationCommand(commandID, i, e)
}

// NormalizeIntegrationHeadChange validates and converts the original Studio
// dispatch response. Query/reconciliation observations never establish
// NotStarted. The caller retains errors/evidence; this does not perform Git I/O.
func NormalizeIntegrationHeadChange(i flow.IntegrationIntent, e studio.IntegrationPublishEvidence) (flow.IntegrationHeadChangeEvidence, error) {
	q, b := i.Request, i.Candidate.Binding
	origin := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if e.Outcome != "head_changed" || e.EffectState != "not_started" || e.RefConfirmed {
		return flow.IntegrationHeadChangeEvidence{}, flow.ErrIntegrationReconciliationRequired
	}
	if e.Intent != i.Identity || e.Reservation != i.Reservation || e.Origin != origin {
		return flow.IntegrationHeadChangeEvidence{}, flow.ErrStaleRun
	}
	if e.IntegrationGitTarget.RepositoryRefKey != i.Candidate.IntegrationGitTargetKey || e.IntegrationGitTarget.BranchRef != i.Candidate.IntegrationBranchRef || e.ExpectedHead != b.Head || e.Commit != b.Commit || e.Tree != b.Tree {
		return flow.IntegrationHeadChangeEvidence{}, flow.ErrInvalidResult
	}
	return flow.IntegrationHeadChangeEvidence{Intent: i.Identity, Reservation: i.Reservation, Binding: b, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: i.Candidate.IntegrationBranchRef, ObservedHead: e.ObservedHead, NotStarted: true}, nil
}
