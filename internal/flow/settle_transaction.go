package flow

import (
	"context"
	"database/sql"
)

// Fresh acceptance is separate from sealed-result replay, but all writes use the
// caller's transaction. In particular, projections never observe source success
// without the corresponding development completion contract.
func (s *store) settleFreshResult(ctx context.Context, tx *sql.Tx, c SettleCommand, expansion *DevelopmentExpansionApplication, digest [32]byte) (SettleReceipt, failureDecision, error) {
	var receipt SettleReceipt
	var decision failureDecision
	q, n, err := s.settlementRun(ctx, tx, c)
	if err != nil {
		return receipt, decision, err
	}
	if err = settleRunCalls(ctx, tx, c); err != nil {
		return receipt, decision, err
	}
	if err = validateSettlement(c, n); err != nil {
		return receipt, decision, err
	}
	next, err := prepareDevelopmentSettlement(ctx, tx, q, c, expansion, s.runtime.policy.Capacity)
	if err != nil {
		return receipt, decision, err
	}
	receipt = SettleReceipt{RunID: c.RunID, ResultID: c.ResultID, Artifacts: make(map[string]ArtifactBinding)}
	if c.Class == "success" && c.EffectState == "settled" {
		if err = persistArtifacts(ctx, tx, c, &receipt); err != nil {
			return receipt, decision, err
		}
	}
	if decision, err = persistResult(ctx, tx, c, q, n, digest, canonicalResult(c)); err != nil {
		return receipt, decision, err
	}
	if next != nil {
		if err = persistDevelopmentRevision(ctx, tx, q, *next, expansion.Plan); err != nil {
			return receipt, decision, err
		}
		if err = persistIntegrationHeadChange(ctx, tx, q, c, *next, expansion.Plan); err != nil {
			return receipt, decision, err
		}
		receipt.Expansion = &expansion.Plan
	}
	if err = settleProjections(ctx, tx, q, s.runtime.policy.Capacity); err != nil {
		return receipt, decision, err
	}
	err = persistCommand(ctx, tx, c.Project, c.CommandID, c.RunID, c.RunID, digest, receipt)
	return receipt, decision, err
}
