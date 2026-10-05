package flow

import (
	"context"
	"database/sql"
	"fmt"
)

// Fresh acceptance is separate from sealed-result replay, but all writes use the
// caller's transaction. In particular, projections never observe source success
// without the corresponding development completion contract.
func (s *store) settleFreshResult(ctx context.Context, tx *sql.Tx, c SettleCommand, expansion *DevelopmentExpansionApplication, digest [32]byte) (SettleReceipt, failureDecision, error) {
	var receipt SettleReceipt
	var decision failureDecision
	q, n, err := s.settlementRun(ctx, tx, c)
	if err != nil {
		return receipt, decision, fmt.Errorf("load settlement run: %w", err)
	}
	if err = validateSettlement(c, n); err != nil {
		return receipt, decision, err
	}
	conflict, err := prepareIntegrationConflict(ctx, tx, q, c)
	if err != nil {
		return receipt, decision, fmt.Errorf("prepare integration conflict: %w", err)
	}
	next, err := prepareDevelopmentSettlement(ctx, tx, q, c, expansion)
	if err != nil {
		return receipt, decision, fmt.Errorf("prepare development settlement: %w", err)
	}
	receipt = SettleReceipt{RunID: c.RunID, ResultID: c.ResultID, Artifacts: make(map[string]ArtifactBinding)}
	if err = persistSettlementArtifacts(ctx, tx, q, c, &receipt); err != nil {
		return receipt, decision, fmt.Errorf("persist settlement artifacts: %w", err)
	}
	projection := c
	if conflict != nil && c.Class == "success" {
		// Accept the business evidence without marking Prepare/Run successful.
		// Keep the original command immutable for result-digest replay.
		projection.Class = "parked"
		projection.Reason = "integration_conflict"
	}
	if decision, err = persistResult(ctx, tx, projection, q, n, digest, canonicalResult(c)); err != nil {
		return receipt, decision, fmt.Errorf("persist result: %w", err)
	}
	if err = persistKnowledgeReconcilePending(ctx, tx, q, c); err != nil {
		return receipt, decision, fmt.Errorf("persist knowledge reconcile: %w", err)
	}
	if err = persistSettlementExpansion(ctx, tx, &s.runtime, q, c, next, expansion, &receipt); err != nil {
		return receipt, decision, fmt.Errorf("persist settlement expansion: %w", err)
	}
	if err = persistIntegrationConflict(ctx, tx, conflict, next); err != nil {
		return receipt, decision, fmt.Errorf("persist integration conflict: %w", err)
	}
	if err = persistConflictInvestigationSource(ctx, tx, &s.runtime, q, c, digest, conflict); err != nil {
		return receipt, decision, fmt.Errorf("persist conflict investigation: %w", err)
	}
	if err = settleProjections(ctx, tx, q); err != nil {
		return receipt, decision, fmt.Errorf("settle projections: %w", err)
	}
	if receipt.Completion, err = loadAttemptCompletion(ctx, tx, c.Project, c.RunID); err != nil {
		return receipt, decision, err
	}
	err = persistCommand(ctx, tx, c.Project, c.CommandID, c.RunID, c.RunID, digest, receipt)
	return receipt, decision, err
}

func persistSettlementArtifacts(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, receipt *SettleReceipt) error {
	if c.Class == "success" && c.EffectState == "settled" {
		if err := persistArtifacts(ctx, tx, c, receipt); err != nil {
			return fmt.Errorf("artifacts: %w", err)
		}
	}
	if err := persistDevelopmentHandoff(ctx, tx, q, c); err != nil {
		return fmt.Errorf("development handoff: %w", err)
	}
	return nil
}

func persistSettlementExpansion(ctx context.Context, tx *sql.Tx, rt *runtimeState, q ExecutionRequest, c SettleCommand, next *GoalBundle, expansion *DevelopmentExpansionApplication, receipt *SettleReceipt) error {
	if next == nil {
		if c.ReviewIntegration != nil {
			return ErrInvalidResult
		}
		return nil
	}
	if err := persistDevelopmentRevision(ctx, tx, q, *next, expansion.Plan); err != nil {
		return err
	}
	if err := persistIntegrationHeadChange(ctx, tx, rt, q, c, *next, expansion.Plan); err != nil {
		return err
	}
	if err := persistIntegrationMainFallback(ctx, tx, rt, q, c, *next, expansion.Plan); err != nil {
		return err
	}
	if err := releaseIntegrationFindingRound(ctx, tx, rt, q, c, *next, expansion.Plan); err != nil {
		return err
	}
	receipt.Expansion = &expansion.Plan
	if triageMaterial(lineageTask(*next, q.Task).Workflow, q.WorkUnit) != nil {
		return nil
	}
	var err error
	receipt.Readiness, err = settleReviewReadiness(ctx, tx, q, c, *next)
	return err
}
