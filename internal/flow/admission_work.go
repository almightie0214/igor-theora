package flow

import (
	"context"
	"database/sql"
)

// QueryAdmissionWork projects dependency-ready work in the approved Project
// scope in one Flow read. Resource occupancy never removes material needed to
// prepare a candidate. This query neither allocates Run identities nor writes.
func (r Root) QueryAdmissionWork(ctx context.Context, project ProjectKey) (out []WorkRequirement, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	err = s.write(ctx, func(tx *sql.Tx) error {
		if s.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		var err error
		out, err = loadAdmissionWork(ctx, tx, project, &s.runtime)
		return err
	})
	return out, err
}

func loadAdmissionWork(ctx context.Context, tx *sql.Tx, project ProjectKey, rt *runtimeState) ([]WorkRequirement, error) {
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, project, ExecutionScopeSelection{}, rt)
	if err != nil {
		return nil, err
	}
	p := ExecutionScopePreview{Observation: snapshot.Observation, Control: snapshot.Control}
	for _, ref := range snapshot.Members {
		p.Decision.Required = append(p.Decision.Required, ScopeRequiredTask{Ref: ref})
	}
	if err = observeScopeCandidates(ctx, tx, ScopePreviewRequest{Project: project}, snapshot, &p); err != nil {
		return nil, err
	}
	observation, err := readWorkObservation(ctx, tx, ExecutionRequest{Project: project})
	if err != nil {
		return nil, err
	}
	var out []WorkRequirement
	resumable, err := resumableClaims(ctx, tx, ClaimCommand{Project: project}, observation.Scope, rt)
	if err != nil {
		return nil, err
	}
	for _, request := range resumable {
		current := observation
		current.State, current.RetryEligible = WorkRunning, true
		work, err := buildWorkRequirement(ctx, tx, request, current)
		if err != nil {
			return nil, err
		}
		out = append(out, work)
	}
	goals := make(map[GoalID]RuntimeQuery)
	for _, goal := range snapshot.Goals {
		goals[goal.Snapshot.Bundle.ID] = goal
	}
	for _, node := range p.Units {
		if !node.DependencyReady {
			continue
		}
		goal := goals[node.Ref.Goal]
		work, err := planWorkRequirement(ctx, tx, goal.Snapshot, node.WorkUnit, observation)
		if err != nil {
			return nil, err
		}
		work.Observation.RetryAfter = goal.RetryAfter
		out = append(out, work)
	}
	return out, nil
}

func planWorkRequirement(ctx context.Context, tx *sql.Tx, s DecisionSnapshot, node WorkID, observation WorkObservation) (WorkRequirement, error) {
	q, err := planWorkRequest(s, node)
	if err != nil {
		return WorkRequirement{}, err
	}
	q.ScopeRevision = observation.Scope.Revision
	if err = loadContinuation(ctx, tx, &q); err != nil {
		return WorkRequirement{}, err
	}
	if err = planWorkflowSession(ctx, tx, &q); err != nil {
		return WorkRequirement{}, err
	}
	observation.State = s.Units[node].State
	observation.RetryEligible = s.Units[node].RetryNotBefore == 0
	return buildWorkRequirement(ctx, tx, q, observation)
}

// ExpectedWork is optional preparation evidence, not a second authoritative
// store. Exact command replay precedes this check in claimPrepared.
func validatePreparedWork(ctx context.Context, tx *sql.Tx, project ProjectKey, expected map[GoalID]map[WorkID][32]byte, rt *runtimeState) error {
	if expected == nil {
		return nil
	}
	work, err := loadAdmissionWork(ctx, tx, project, rt)
	if err != nil {
		return err
	}
	current := make(map[GoalID]map[WorkID][32]byte)
	for _, w := range work {
		if current[w.Request.Goal] == nil {
			current[w.Request.Goal] = make(map[WorkID][32]byte)
		}
		current[w.Request.Goal][w.Request.WorkUnit] = w.Digest
		if w.Observation.State == WorkPending && w.Observation.RetryEligible && expected[w.Request.Goal][w.Request.WorkUnit] == ([32]byte{}) {
			return ErrWorkRequirementStale
		}
	}
	for goal, nodes := range expected {
		for node, digest := range nodes {
			if digest == [32]byte{} || current[goal][node] != digest {
				return ErrWorkRequirementStale
			}
		}
	}
	return nil
}
