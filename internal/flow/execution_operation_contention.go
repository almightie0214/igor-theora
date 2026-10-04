package flow

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// Occupancy belongs to this live runtime. Durable operation rows preserve
// history and duplicate-call identity, never ownership after a process ends.
type executionOperationIdentity struct {
	Project            ProjectKey
	RunID, OperationID string
}

// Recovery shares the immutable operation identity, but its currently running
// native body ends independently of a receipt from the original invocation.
type executionOperationLifetime struct {
	ExecutionOperation
	recovering bool
}

var ErrOperationContended = errors.New("execution operation has a live owner")

func (s *store) executionOperationAvailable(ctx context.Context, tx *sql.Tx, q ExecutionRequest, id, key string) error {
	if s.operationBlockers(q, id, key) {
		return ErrOperationContended
	}
	return s.staticOperationBlockers(q, key)
}

func (s *store) operationBlockers(q ExecutionRequest, id, key string) bool {
	for owner, operation := range s.runtime.liveOperations {
		if operation.Key != key {
			continue
		}
		if owner.Project == q.Project && owner.RunID == q.RunID && owner.OperationID == id {
			continue
		}
		return true
	}
	return false
}

func (s *store) staticOperationBlockers(q ExecutionRequest, key string) error {
	for owner, resources := range s.runtime.liveExecutions {
		if owner.Project == q.Project && owner.RunID == q.RunID {
			continue
		}
		if slices.Contains(resources.EffectKeys, key) {
			return ErrOperationContended
		}
	}
	return nil
}

func (s *store) validateOperationClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	if err := s.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID}); err != nil {
		return err
	}
	if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
		return err
	}
	scope, current, err := currentExecutionScope(ctx, tx, q.Project)
	if err != nil {
		return err
	}
	if !current || !slices.Contains(scope.Members, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
		return ErrExecutionHeld
	}
	return nil
}

func (s *store) finishLiveOperation(project ProjectKey, run, operation string) {
	s.writer.Lock()
	defer s.writer.Unlock()
	identity := executionOperationIdentity{project, run, operation}
	if !s.runtime.liveOperations[identity].recovering {
		delete(s.runtime.liveOperations, identity)
	}
}
