package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// IntegrationConfirmationCommand accepts only trusted Studio reconciliation
// evidence. Update acknowledgements and unknown observations cannot complete a
// Task. Call Flow.ConfirmIntegration with the returned command; no Git I/O occurs
// under Flow's transaction and no current Run replaces the original intent owner.
func IntegrationConfirmationCommand(commandID string, i flow.IntegrationIntent, e studio.IntegrationPublishEvidence) (flow.ConfirmIntegrationCommand, error) {
	if e.Outcome != "ref_confirmed" || e.EffectState != "confirmed" || !e.RefConfirmed {
		return flow.ConfirmIntegrationCommand{}, flow.ErrIntegrationReconciliationRequired
	}
	if e.ObservedHead != i.Candidate.Binding.Commit {
		return flow.ConfirmIntegrationCommand{}, flow.ErrInvalidResult
	}
	return integrationObservationCommand(commandID, i, e)
}

func integrationObservationCommand(commandID string, i flow.IntegrationIntent, e studio.IntegrationPublishEvidence) (flow.ConfirmIntegrationCommand, error) {
	q, b := i.Request, i.Candidate.Binding
	origin := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if e.Intent != i.Identity || e.Reservation != i.Reservation || e.Origin != origin {
		return flow.ConfirmIntegrationCommand{}, flow.ErrStaleRun
	}
	if e.IntegrationGitTarget.RepositoryRefKey != i.Candidate.IntegrationGitTargetKey || e.IntegrationGitTarget.BranchRef != i.Candidate.IntegrationBranchRef || e.ExpectedHead != b.Head || e.Commit != b.Commit || e.Tree != b.Tree {
		return flow.ConfirmIntegrationCommand{}, flow.ErrInvalidResult
	}
	return flow.ConfirmIntegrationCommand{Project: q.Project, CommandID: commandID, Evidence: flow.IntegrationConfirmationEvidence{Intent: i.Identity, Reservation: i.Reservation, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Binding: b, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: i.Candidate.IntegrationBranchRef, ObservedHead: e.ObservedHead}}, nil
}
