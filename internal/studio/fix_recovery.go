package studio

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
)

// Fresh recovery keeps the accepted assignment and account, but the selected
// Session alone determines whether this Fix has current progress to continue.
func (s *Store) admitRecoveredFix(ctx context.Context, c FixCommand, assignment FixAssignmentMaterial, digest [32]byte, remaining string, implementation RunManifest) (RunManifest, error) {
	q := c.Request
	if q.ContextSourceRun != "" {
		return s.continueRecoveredFix(ctx, c, digest, implementation)
	}
	if q.WorkspaceSourceRun != "" || q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 || len(q.Checkpoint) != 0 {
		return RunManifest{}, ErrConflict
	}
	evidence := FixAdmission{AssignmentDigest: digest, Mode: assignment.Mode, PreviousRun: implementation.ID, PreviousManifest: implementation.Digest, BudgetIdentity: budgetIdentity(implementation.Admission)}
	lane, err := s.fixLane(ctx, c, assignment, implementation)
	if err != nil {
		return RunManifest{}, err
	}
	q.RemainingWork = remaining
	next := AdmissionCommand{fix: &evidence, Lane: lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: c.Crew, Budget: c.Budget, Execution: c.Execution, ContextView: fmt.Sprintf("fix-%x", digest)}
	next.current = func(ctx context.Context, tx *sql.Tx) error {
		return priorBudgetTerminal(ctx, tx, implementation.ID)
	}
	return s.AdmitFreshWork(ctx, next)
}

func (s *Store) continueRecoveredFix(ctx context.Context, c FixCommand, digest [32]byte, implementation RunManifest) (RunManifest, error) {
	previous, err := s.WorkSession(ctx, c.Request)
	if err != nil {
		return RunManifest{}, err
	}
	old, q := previous.Admission, c.Request
	if old.Fix == nil || old.Recovery == nil || old.Fix.AssignmentDigest != digest || old.Fix.BudgetIdentity != budgetIdentity(implementation.Admission) || !reflect.DeepEqual(q.FreshRecovery, old.Origin.WorkExecution.FreshRecovery) {
		return RunManifest{}, ErrConflict
	}
	if q.WorkUnit != old.Origin.WorkExecution.WorkUnit || c.Execution.Workspace != old.Execution.Workspace || q.WorkspaceSourceRun != q.ContextSourceRun {
		return RunManifest{}, ErrConflict
	}
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return RunManifest{}, err
	}
	if !continuationCrewAllowed(previous, result, c.Crew) {
		return RunManifest{}, ErrConflict
	}
	evidence := *old.Fix
	evidence.PreviousRun, evidence.PreviousManifest, evidence.Checkpoint, evidence.Resumed = previous.ID, previous.Digest, result.Progress, true
	c.Budget.PreviousRun = previous.ID
	if result.Run == "" {
		c.Budget.PreviousRun = old.Budget.PreviousRun
	}
	seal := *old.Recovery
	seal.PreviousRun = c.Budget.PreviousRun
	next := AdmissionCommand{fix: &evidence, recovery: &seal, Lane: old.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: c.Crew, Budget: c.Budget, Execution: c.Execution, ContextView: old.ContextView}
	if err = s.recoverWorkLane(ctx, &next, previous); err != nil {
		return RunManifest{}, err
	}
	return s.Admit(ctx, next)
}
