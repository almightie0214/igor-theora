package flow

import (
	"context"
	"database/sql"
)

// Membership is the approved Task set, not a fresh evaluation of selection or a
// Graph revision equality check: authorized repair rounds retain Task identity.
func scopeClaimAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionScopeReceipt, ExecutionPolicyReceipt, string, error) {
	scope, err := loadExecutionScope(ctx, tx, project)
	if err != nil {
		return scope, ExecutionPolicyReceipt{}, "", err
	}
	if scope.Revision == 0 {
		return scope, ExecutionPolicyReceipt{}, "execution_scope_required", nil
	}
	policy, reason, err := executionPolicyAdmission(ctx, tx, project)
	return scope, policy, reason, err
}

func scopeClaimCandidates(scope ExecutionScopeReceipt, goal GoalID, ready []NodeDecision, o DecisionObservation) ([]NodeDecision, string) {
	if len(ready) == 0 {
		if o.ActiveSlots+o.QuarantinedSlots >= o.Capacity {
			return nil, "capacity_wait"
		}
		return nil, "waiting_dependency"
	}
	members := make(map[ScopeTaskRef]bool, len(scope.Members))
	for _, member := range scope.Members {
		members[member] = true
	}
	var included []NodeDecision
	for _, candidate := range ready {
		if members[ScopeTaskRef{Goal: goal, Task: candidate.Task}] {
			included = append(included, candidate)
		}
	}
	if len(included) == 0 {
		return nil, "execution_scope_excluded"
	}
	return included, ""
}
