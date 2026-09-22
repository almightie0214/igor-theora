package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// The same supervisor may change its approved model route after a proven
// unsupported-model stop. This never changes the budget policy or authority.
func sameBudgetExceptSupervisorRoute(before, after BudgetSnapshot) bool {
	old, err := CaptureCrewMaterial(before.Supervisor, sha256.Sum256(before.Supervisor))
	if err != nil {
		return false
	}
	next, err := CaptureCrewMaterial(after.Supervisor, sha256.Sum256(after.Supervisor))
	if err != nil || !old.sameAuthorityExceptRoute(next) {
		return false
	}
	after.Supervisor = before.Supervisor
	return string(budgetLimits(before)) == string(budgetLimits(after))
}

func (s *Store) ValidateWorkContinuationBudget(ctx context.Context, project string, previous AgentRunID, next BudgetSnapshot) error {
	m, err := s.RunManifest(ctx, project, previous)
	if err != nil {
		return err
	}
	r, err := s.workSessionResult(ctx, m)
	if err != nil {
		return err
	}
	if r.Outcome != "model_capability_options_unavailable" || !sameBudgetExceptSupervisorRoute(m.Admission.Budget, next) {
		return ErrConflict
	}
	return nil
}

func supervisorRouteContinuation(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, prior BudgetSnapshot) bool {
	if a.Origin.NodeRun.ContinuationRun == "" || a.Budget.PreviousRun == "" || !sameBudgetExceptSupervisorRoute(prior, a.Budget) {
		return false
	}
	var node string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT s.node_run,l.result FROM studio_runs s JOIN studio_loops l USING(run_id) WHERE s.project=? AND s.run_id=?`, a.Origin.NodeRun.Project, a.Budget.PreviousRun).Scan(&node, &raw)
	var result LoopResult
	return err == nil && node == a.Origin.NodeRun.ContinuationRun && json.Unmarshal(raw, &result) == nil && result.Outcome == "model_capability_options_unavailable"
}
