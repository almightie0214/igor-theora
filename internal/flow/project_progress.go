package flow

import (
	"context"
	"database/sql"
	"errors"
)

// ExecutionScopeProgress is an observation of fixed approval, not a new lifecycle
// or recomputation of Selection (which could silently include newly published work).
type ExecutionScopeProgress struct {
	Project       ProjectKey
	ScopeRevision uint64
	Complete      bool
	Remaining     []ScopeTaskRef
	Goals         []ScopeGoalProgress
	ExistingRuns  []ScopeExistingRun
}

type ScopeGoalProgress struct {
	Goal                   GoalID
	State                  GoalState
	RemainingTasks         int
	ExcludedRemainingTasks int
}

// QueryExecutionScopeProgress validates current template completion evidence in a
// single read snapshot. Excluded work is counted, never skipped or rewritten.
func (r Root) QueryExecutionScopeProgress(ctx context.Context, project ProjectKey) (out ExecutionScopeProgress, err error) {
	if err = validateCommandIdentity(project, "progress"); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed || !s.runtime.initialized {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, project, ExecutionScopeSelection{Mode: ScopeProject}, &s.runtime)
	if err != nil {
		return out, err
	}
	return scopeProgress(project, snapshot)
}

func scopeProgress(project ProjectKey, s scopePreviewSnapshot) (ExecutionScopeProgress, error) {
	out := ExecutionScopeProgress{Project: project, ScopeRevision: s.Revision, Complete: s.Revision != 0, ExistingRuns: s.Runs}
	var snapshots []DecisionSnapshot
	for _, q := range s.Goals {
		snapshots = append(snapshots, q.Snapshot)
	}
	index, _, err := indexScopeSnapshots(project, snapshots)
	if err != nil {
		return ExecutionScopeProgress{}, err
	}
	members := make(map[ScopeTaskRef]bool, len(s.Members))
	for _, ref := range s.Members {
		members[ref] = true
		// Missing/canceled current definitions cannot count as successful completion.
		if index[ref].state != TaskSucceeded {
			out.Remaining = append(out.Remaining, ref)
			out.Complete = false
		}
	}
	for i, run := range out.ExistingRuns {
		out.ExistingRuns[i].Included = members[run.Ref]
		if members[run.Ref] {
			out.Complete = false
		}
	}
	for _, q := range s.Goals {
		// Dependency-derived skips do not replace lifecycle retained by the owner
		// for excluded work. Completion counts still require current evidence.
		goal := ScopeGoalProgress{Goal: q.Snapshot.Bundle.ID, State: q.Goal}
		for _, task := range q.Snapshot.Bundle.Tasks {
			ref := ScopeTaskRef{Goal: goal.Goal, Task: task.ID}
			if index[ref].state != TaskSucceeded {
				goal.RemainingTasks++
				if !members[ref] {
					goal.ExcludedRemainingTasks++
				}
			}
		}
		out.Goals = append(out.Goals, goal)
	}
	return out, nil
}
