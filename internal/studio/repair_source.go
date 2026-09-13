package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// RepairSourceObservation is a trusted composition query. The manifest remains
// local to Bridge; a Maestro assessment exposes only its verified lineage and
// bounded authority facts, never the private checkpoint or invocation context.
type RepairSourceObservation struct {
	Manifest        RunManifest
	Budget          BudgetSummary
	EffectsSettled  bool
	BudgetAvailable bool
}

// InspectRepairSource reads the current accounting head and actual effect
// records. A completed historic manifest alone is not evidence that its work is
// quiescent or that a successor still has an available cumulative allowance.
func (s *Store) InspectRepairSource(ctx context.Context, project, nodeRun string, ceiling BudgetSnapshot) (out RepairSourceObservation, err error) {
	out.Manifest, err = s.NodeRunManifest(ctx, project, nodeRun)
	if err != nil {
		return out, err
	}
	m := out.Manifest
	if m.Admission.Origin.NodeRun == nil || m.Admission.Review != nil {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		out.Budget, out.EffectsSettled, e = repairSourceBudget(ctx, tx, m)
		return e
	})
	if err != nil || !out.EffectsSettled {
		return out, err
	}
	out.EffectsSettled, err = s.repairEffectsSettled(ctx, m)
	if err != nil {
		return out, err
	}
	out.BudgetAvailable = out.EffectsSettled && repairBudgetAvailable(out.Budget, ceiling)
	return out, nil
}

func repairSourceBudget(ctx context.Context, tx *sql.Tx, m RunManifest) (out BudgetSummary, settled bool, err error) {
	var head AgentRunID
	var raw, resultRaw []byte
	err = tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, budgetIdentity(m.Admission)).Scan(&head, &raw)
	if err != nil {
		return out, false, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, false, err
	}
	if err = validateBudgetLineage(out); err != nil {
		return out, false, err
	}
	if head != m.ID || out.Identity != budgetIdentity(m.Admission) {
		return out, false, nil
	}
	err = tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&resultRaw)
	if err != nil {
		return out, false, err
	}
	if len(resultRaw) == 0 {
		return out, false, nil
	}
	var result LoopResult
	if err = json.Unmarshal(resultRaw, &result); err != nil {
		return out, false, err
	}
	if result.Run != m.ID || result.ManifestDigest != m.Digest || result.Budget == nil {
		return out, false, ErrConflict
	}
	settled = nativeBudgetSettled(out) && nativeBudgetSettled(*result.Budget) && result.Outcome != "interrupted" && result.Outcome != string(EffectUnknown)
	return
}

func repairBudgetAvailable(b BudgetSummary, current BudgetSnapshot) bool {
	for _, limits := range []BudgetSnapshot{b.Limits, current} {
		if reached(limits.InputTokens, b.InputTokens) || reached(limits.OutputTokens, b.OutputTokens) || reached(limits.WallMilliseconds, b.WallMilliseconds) {
			return false
		}
		if !repairOptionalMeter(limits.ReasoningTokens, b.ReasoningTokens) || !repairOptionalMeter(limits.CostMicros, b.CostMicros) {
			return false
		}
	}
	return true
}

func repairOptionalMeter(limit *BudgetLimit, used *uint64) bool {
	return limit == nil || (used != nil && !reached(limit, *used))
}
