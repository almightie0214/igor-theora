package flow

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
)

type scopeCandidate struct {
	Preview   ScopePreviewNode
	Priority  int
	Key       TaskKey
	WorkKey   WorkKey
	Resources ExecutionResources
	Transfer  *ExecutionResources
}

func observeScopeCandidates(ctx context.Context, tx *sql.Tx, request ScopePreviewRequest, s scopePreviewSnapshot, p *ExecutionScopePreview) error {
	held, err := loadExecutionResources(ctx, tx)
	if err != nil {
		return err
	}
	members := make(map[ScopeTaskRef]bool)
	for _, task := range p.Decision.Required {
		members[task.Ref] = true
	}
	executionHolds, err := loadActiveExecutionHolds(ctx, tx, request.Project)
	if err != nil {
		return err
	}
	var candidates []scopeCandidate
	for _, q := range s.Goals {
		next, err := observeScopeGoal(ctx, tx, request, q, members, held, executionHolds, p)
		if err != nil {
			return err
		}
		candidates = append(candidates, next...)
	}
	observeScopeControlWaits(p)
	selectScopeCandidates(candidates, held, s, p)
	sort.Slice(p.Units, func(i, j int) bool {
		a, b := p.Units[i], p.Units[j]
		if a.Ref.Goal != b.Ref.Goal {
			return a.Ref.Goal < b.Ref.Goal
		}
		if a.Ref.Task != b.Ref.Task {
			return a.Ref.Task < b.Ref.Task
		}
		return a.WorkUnit < b.WorkUnit
	})
	return nil
}

// Pause reasons supplement dependency/resource evidence, even when those
// independent fences already kept a WorkUnit out of the candidate list.
func observeScopeControlWaits(p *ExecutionScopePreview) {
	for i := range p.Units {
		n := &p.Units[i]
		if p.Control.Paused {
			n.Reasons = append(n.Reasons, DecisionReason{Code: "execution_paused"})
		}
		sortReasons(n.Reasons)
	}
}

// Selection consumes a local hypothetical resource set, never leases.
func selectScopeCandidates(candidates []scopeCandidate, held []ExecutionResources, s scopePreviewSnapshot, p *ExecutionScopePreview) {
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if a.Preview.Ref.Goal != b.Preview.Ref.Goal {
			return a.Preview.Ref.Goal < b.Preview.Ref.Goal
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		if a.Preview.Ref.Task != b.Preview.Ref.Task {
			return a.Preview.Ref.Task < b.Preview.Ref.Task
		}
		// Match DecideFrontier's within-Task ordering consumed by Claim.
		return a.WorkKey < b.WorkKey
	})
	if p.Control.Paused {
		return
	}
	for _, c := range candidates {
		code := ""
		candidateHeld := held
		if c.Transfer != nil {
			candidateHeld = removeResourceHold(held, *c.Transfer)
		}
		if previewResourceConflict(c.Resources, candidateHeld) {
			code = "resource_wait"
		}
		if code != "" {
			addScopeCandidateWait(p, c.Preview, code)
			continue
		}
		p.ClaimCandidates = append(p.ClaimCandidates, c.Preview)
		held = append(candidateHeld, c.Resources)
	}
}

func observeScopeGoal(ctx context.Context, tx *sql.Tx, request ScopePreviewRequest, q RuntimeQuery, members map[ScopeTaskRef]bool, held []ExecutionResources, executionHolds map[ExecutionTarget]ExecutionStopReceipt, p *ExecutionScopePreview) ([]scopeCandidate, error) {
	b := q.Snapshot.Bundle
	// Parallel dependency readiness is separate from current physical availability.
	parallel, err := DecideFrontier(request.Project, b.ID, scopeDependencySnapshot(q.Snapshot), DecisionObservation{})
	if err != nil {
		return nil, err
	}
	frontier, err := DecideFrontier(request.Project, b.ID, q.Snapshot, p.Observation)
	if err != nil {
		return nil, err
	}
	var candidates []scopeCandidate
	for _, task := range sortedReadyTasks(b.Tasks) {
		ref := ScopeTaskRef{Goal: b.ID, Task: task.ID}
		if !members[ref] {
			continue
		}
		target := ExecutionTarget{Kind: TargetTask, Project: request.Project, Goal: b.ID, Task: task.ID}
		targetHeld := len(effectiveExecutionHolds(target, executionHolds)) != 0
		for _, node := range task.Workflow.Units {
			n := ScopePreviewNode{Ref: ref, WorkUnit: node.ID, State: frontier.Units[node.ID].State, Reasons: append([]DecisionReason(nil), frontier.Units[node.ID].Reasons...), Evidence: q.Units[node.ID], DependencyReady: parallel.Units[node.ID].Ready}
			n.Reasons = append(n.Reasons, n.Evidence.Reasons...)
			if targetHeld {
				n.Reasons = append(n.Reasons, DecisionReason{Code: "execution_held"})
				sortReasons(n.Reasons)
				p.Units = append(p.Units, n)
				continue
			}
			if n.State == WorkFailed {
				n.Reasons = append(n.Reasons, DecisionReason{Code: "failed"})
			}
			if n.DependencyReady {
				scope, candidateHeld, transfer, inspect, err := previewNodeResource(ctx, tx, request, b.ID, task, node.ID, frontier.Units[node.ID].Ready, held, &n)
				if err != nil {
					return nil, err
				}
				if !inspect {
					sortReasons(n.Reasons)
					p.Units = append(p.Units, n)
					continue
				}
				allowed, err := observeScopeResource(ctx, tx, task, request.Project, &n, scope, candidateHeld)
				if err != nil {
					return nil, err
				}
				if allowed && frontier.Units[node.ID].Ready {
					candidates = append(candidates, scopeCandidate{Preview: n, Priority: task.Priority, Key: task.Key, WorkKey: node.Key, Resources: scope, Transfer: transfer})
				}
			}
			sortReasons(n.Reasons)
			p.Units = append(p.Units, n)
		}
	}
	return candidates, nil
}

func scopeDependencySnapshot(snapshot DecisionSnapshot) DecisionSnapshot {
	dependency := snapshot
	dependency.Units = make(map[WorkID]WorkSnapshot, len(snapshot.Units))
	for id, node := range snapshot.Units {
		node.RetryNotBefore = 0
		dependency.Units[id] = node
	}
	return dependency
}

func previewNodeResource(ctx context.Context, tx *sql.Tx, request ScopePreviewRequest, goal GoalID, task Task, node WorkID, ready bool, held []ExecutionResources, preview *ScopePreviewNode) (ExecutionResources, []ExecutionResources, *ExecutionResources, bool, error) {
	scope, ok := request.Resources[goal][node]
	candidateHeld := held
	var transfer *ExecutionResources
	binding, development := developmentBinding(task.Workflow, node)
	if development && !binding.Retired && binding.Stage == DevelopmentFinalize {
		_, inherited, found, err := loadDevelopmentHandoff(ctx, tx, request.Project, task.ID, node)
		if err != nil {
			return scope, held, nil, false, err
		}
		if !found {
			preview.Reasons = append(preview.Reasons, DecisionReason{Code: "resource_wait"})
			return scope, held, nil, false, nil
		}
		scope, ok, transfer = inherited, true, &inherited
		candidateHeld = removeResourceHold(held, inherited)
	}
	if request.Resources != nil && !ok {
		if ready {
			return scope, held, nil, false, invalid(InvalidScope, "preview.resources", fmt.Sprintf("missing dependency-ready WorkUnit scope for %s", node))
		}
		return scope, held, nil, false, nil
	}
	return scope, candidateHeld, transfer, true, nil
}

func observeScopeResource(ctx context.Context, tx *sql.Tx, task Task, project ProjectKey, n *ScopePreviewNode, scope ExecutionResources, held []ExecutionResources) (bool, error) {
	_, allowed, err := integrationClaimEntry(ctx, tx, task, project, n.WorkUnit)
	if err != nil {
		return false, err
	}
	if !allowed {
		n.Reasons = append(n.Reasons, DecisionReason{Code: "integration_wait"})
	}
	if previewResourceConflict(scope, held) {
		n.Reasons = append(n.Reasons, DecisionReason{Code: "resource_wait"})
		allowed = false
	}
	return allowed, nil
}

func previewResourceConflict(scope ExecutionResources, held []ExecutionResources) bool {
	for _, other := range held {
		if resourceScopesConflict(scope, other) {
			return true
		}
	}
	return false
}

func addScopeCandidateWait(p *ExecutionScopePreview, c ScopePreviewNode, code string) {
	for i := range p.Units {
		if p.Units[i].Ref == c.Ref && p.Units[i].WorkUnit == c.WorkUnit {
			p.Units[i].Reasons = append(p.Units[i].Reasons, DecisionReason{Code: code})
			sortReasons(p.Units[i].Reasons)
			return
		}
	}
}
