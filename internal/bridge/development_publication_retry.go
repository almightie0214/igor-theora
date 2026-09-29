package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) recoverDevelopmentPublication(ctx context.Context, i flow.IntegrationIntent, target studio.IntegrationGitTarget) (flow.IntegrationConfirmationReceipt, error) {
	if a.dispatchActive(i.Request) {
		return flow.IntegrationConfirmationReceipt{}, flow.ErrOperationOwnerActive
	}
	source, err := a.root.flow.PrepareIntegrationRetry(ctx, i)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, errors.Join(flow.ErrIntegrationReconciliationRequired, err)
	}
	c := publicationRetryCommand(i, source.Operation.Key, target)
	c.ValidateAuthority = func(ctx context.Context) error { return a.root.flow.ValidateIntegrationRetry(ctx, i) }
	e, err := studio.RetryIntegration(ctx, c)
	if err != nil && e.Outcome != "ref_conflict" {
		return flow.IntegrationConfirmationReceipt{}, errors.Join(flow.ErrIntegrationReconciliationRequired, err)
	}
	if e.Outcome == "ref_conflict" {
		_, err = studio.ResolveIntegrationConflict(ctx, c, func(e studio.IntegrationPublishEvidence) error {
			command, err := IntegrationConflictCommand("development-ref-conflict-"+i.Identity, i, e)
			if err != nil {
				return err
			}
			_, err = a.root.flow.ReconcileIntegrationConflict(ctx, command)
			return err
		})
		return flow.IntegrationConfirmationReceipt{}, err
	}
	joined := e.Outcome == "update_acknowledged"
	if joined {
		e, err = ReconcileIntegrationIntent(ctx, i, target)
		if err != nil {
			return flow.IntegrationConfirmationReceipt{}, err
		}
	}
	command, err := IntegrationConfirmationCommand("development-retry-confirm-"+i.Identity, i, e)
	if err != nil {
		return flow.IntegrationConfirmationReceipt{}, err
	}
	command.PublishJoined = joined
	return a.root.flow.ConfirmIntegration(ctx, command)
}

func publicationRetryCommand(i flow.IntegrationIntent, repository string, target studio.IntegrationGitTarget) studio.PublishIntegrationCommand {
	q, b := i.Request, i.Candidate.Binding
	return studio.PublishIntegrationCommand{SourceGitRepository: repository, IntegrationGitTarget: target, Admission: studio.PublishIntegrationAdmission{
		Intent: i.Identity, Reservation: i.Reservation, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey,
		Origin:    studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken},
		Candidate: studio.CandidateReference{Object: b.Candidate.Object, Digest: b.Candidate.Digest},
		Head:      b.Head, Commit: b.Commit, Tree: b.Tree, ImplementationCommit: i.Candidate.ImplementationCommit, PrepareRun: i.Candidate.PrepareRun,
	}}
}
