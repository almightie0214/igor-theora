package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

// Membership is the approved Task set, not a fresh evaluation of selection or a
// Graph revision equality check: authorized repair rounds retain Task identity.
func scopeClaimAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey) (ExecutionScopeReceipt, string, error) {
	scope, current, err := currentExecutionScope(ctx, tx, project)
	if err != nil {
		return scope, "", err
	}
	if !current {
		return scope, "execution_scope_required", nil
	}
	return scope, "", nil
}

func scopeClaimCandidates(ctx context.Context, tx *sql.Tx, scope ExecutionScopeReceipt, b GoalBundle, ready []WorkDecision) ([]WorkDecision, string, error) {
	if len(ready) == 0 {
		return nil, "waiting_dependency", nil
	}
	members := make(map[ScopeTaskRef]bool, len(scope.Members))
	for _, member := range scope.Members {
		members[member] = true
	}
	var included []WorkDecision
	for _, candidate := range ready {
		if members[ScopeTaskRef{Goal: b.ID, Task: candidate.Task}] {
			included = append(included, candidate)
		}
	}
	if len(included) == 0 {
		return nil, "execution_scope_excluded", nil
	}
	return completionRecoveryClaimCandidates(ctx, tx, scope, b, included)
}

// Start's source recovery owns the retirement decision before its source-owned
// analysis can obtain a new claim. Other Tasks and unrelated analyses remain ready.
func completionRecoveryClaimCandidates(ctx context.Context, tx *sql.Tx, scope ExecutionScopeReceipt, b GoalBundle, ready []WorkDecision) ([]WorkDecision, string, error) {
	paths, err := executionStartRecoveryPaths(ctx, tx, scope)
	if err != nil {
		return nil, "", err
	}
	var included []WorkDecision
	for _, candidate := range ready {
		g := lineageTask(b, candidate.Task).Workflow
		blocked, err := completionRecoveryAnalysisBlocked(ctx, tx, b.Project, candidate, g, paths)
		if err != nil {
			return nil, "", err
		}
		if !blocked {
			included = append(included, candidate)
		}
	}
	if len(included) == 0 {
		return nil, "completion_recovery_pending", nil
	}
	return included, "", nil
}

func executionStartRecoveryPaths(ctx context.Context, tx *sql.Tx, scope ExecutionScopeReceipt) ([]TaskCompletionPath, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, scope.Project, scope.CommandID).Scan(&raw); err != nil {
		return nil, err
	}
	var start ExecutionStartReceipt
	err := json.Unmarshal(raw, &start)
	return start.Paths, err
}

// Filter before Project selection so an awaiting Goal cannot hide ready siblings.
func completionRecoveryProjectCandidates(ctx context.Context, tx *sql.Tx, scope ExecutionScopeReceipt, snapshot scopePreviewSnapshot, candidates []ScopePreviewNode) ([]ScopePreviewNode, error) {
	paths, err := executionStartRecoveryPaths(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	var included []ScopePreviewNode
	for _, candidate := range candidates {
		for _, goal := range snapshot.Goals {
			if goal.Snapshot.Bundle.ID != candidate.Ref.Goal {
				continue
			}
			g := lineageTask(goal.Snapshot.Bundle, candidate.Ref.Task).Workflow
			blocked, err := completionRecoveryAnalysisBlocked(ctx, tx, scope.Project, WorkDecision{Task: candidate.Ref.Task, WorkUnit: candidate.WorkUnit}, g, paths)
			if err != nil {
				return nil, err
			}
			if !blocked {
				included = append(included, candidate)
			}
		}
	}
	return included, nil
}

func completionRecoveryAnalysisBlocked(ctx context.Context, tx *sql.Tx, project ProjectKey, candidate WorkDecision, g WorkflowSpecification, paths []TaskCompletionPath) (bool, error) {
	i := slices.IndexFunc(g.Units, func(n WorkUnit) bool { return n.ID == candidate.WorkUnit })
	if i < 0 || g.Units[i].Investigation == nil {
		return false, nil
	}
	source := g.Units[i].Investigation.Source
	for _, path := range paths {
		if path.Kind != CompletionRecovery || path.Ref != (ScopeTaskRef{Goal: source.Goal, Task: candidate.Task}) || !slices.ContainsFunc(path.Sources, func(s ExecutionStartSource) bool { return s.Run == source.Run }) {
			continue
		}
		recovered, err := taskCompletionPathRecovered(ctx, tx, project, path.Reference)
		return !recovered, err
	}
	return false, nil
}

// The immutable Start path is fulfilled by its exact Flow recovery receipt,
// independently of later attempts, current Task state, or owner availability.
func taskCompletionPathRecovered(ctx context.Context, tx *sql.Tx, project ProjectKey, reference string) (recovered bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_events WHERE project=? AND json_extract(evidence,'$.Kind') IN ('task_completion_continue','task_completion_restart') AND json_extract(evidence,'$.Reference')=?)`, project, reference).Scan(&recovered)
	return
}

func pendingExecutionStartRecoveryPaths(ctx context.Context, tx *sql.Tx, scope ExecutionScopeReceipt) ([]TaskCompletionPath, error) {
	paths, err := executionStartRecoveryPaths(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	var pending []TaskCompletionPath
	for _, path := range paths {
		if path.Kind != CompletionRecovery {
			continue
		}
		recovered, err := taskCompletionPathRecovered(ctx, tx, scope.Project, path.Reference)
		if err != nil {
			return nil, err
		}
		if !recovered {
			pending = append(pending, path)
		}
	}
	return pending, nil
}
