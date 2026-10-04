package bridge

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func preparationOperationCommand(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) (studio.CandidateCommand, bool, error) {
	d := b.Development
	if d == nil || d.Stage != flow.DevelopmentPrepare || d.GitRepository != source.Operation.Key {
		return studio.CandidateCommand{}, false, studio.ErrConflict
	}
	c, found, err := studio.ReadCandidatePreparationCommand(ctx, developmentOrigin(source.Request), d.GitRepository, d.WorktreeRoot)
	if err != nil || !found {
		return c, found, err
	}
	var implementation studio.ImplementationReference
	if err = developmentInput(source.Material, "implementation", &implementation); err != nil {
		return c, true, err
	}
	if c.Implementation != implementation || c.IntegrationGitTarget != d.IntegrationGitTarget || source.Request.Integration == nil || source.Request.Integration.IntegrationGitTargetKey != c.IntegrationGitTarget.RepositoryRefKey {
		return c, true, studio.ErrConflict
	}
	return c, true, nil
}

func (a *agentRuntime) reconcilePreparationOperation(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) error {
	c, found, err := preparationOperationCommand(ctx, source, b)
	if err != nil || !found {
		return err
	}
	observed, err := studio.ObserveCandidatePreparation(ctx, c)
	if err != nil {
		return err
	}
	if !observed.EffectsSettled && observed.Failure == nil {
		if err = a.withDevelopmentRecovery(ctx, source, func() error {
			_, nativeErr := studio.CompleteCandidatePreparation(ctx, c, a.operationRecoveryLease(source, b, c.Workspace.Origin))
			return nativeErr
		}); err != nil {
			return err
		}
		observed, err = studio.ObserveCandidatePreparation(ctx, c)
		if err != nil {
			return err
		}
	}
	if !observed.EffectsSettled {
		return nil
	}
	var failure error
	if observed.Failure != nil {
		failure = observed.Failure
	}
	q := source.Request
	evidence, err := preparationEvidence(q, observed.Reference, failure)
	if err != nil {
		return err
	}
	result, err := flow.CompleteDevelopmentPrepareResult(agentResultCommand(q), q, evidence)
	if err != nil {
		return err
	}
	_, err = a.root.flow.AcceptExecutionOperationResult(ctx, source, observed.Digest, result, "")
	return err
}

// Read the original candidate/failure before observing today's target head. The
// new claim is authorized to consume that owner result, not repeat Prepare.
func (a *agentRuntime) replayPreparationOperation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (flow.DevelopmentPrepareEvidence, bool, error) {
	var empty flow.DevelopmentPrepareEvidence
	source, err := a.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "prepare")
	if errors.Is(err, sql.ErrNoRows) {
		return empty, false, nil
	}
	if err != nil {
		return empty, true, err
	}
	if source.Operation.State != "settled" {
		return empty, true, flow.ErrOperationReplayed
	}
	c, found, err := preparationOperationCommand(ctx, source, b)
	if err != nil || !found {
		return empty, true, errors.Join(studio.ErrConflict, err)
	}
	observed, err := studio.ObserveCandidatePreparation(ctx, c)
	if err != nil || !observed.EffectsSettled {
		return empty, true, errors.Join(studio.ErrConflict, err)
	}
	if observed.Failure != nil {
		err = observed.Failure
	}
	evidence, err := preparationEvidence(q, observed.Reference, err)
	return evidence, true, err
}
