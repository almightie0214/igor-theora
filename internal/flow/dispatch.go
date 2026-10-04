package flow

import (
	"context"
	"database/sql"
	"errors"
)

// ExecutionDispatch is one exact live executor authority. It is transient
// delivery identity, not a public control target or a new source of authority.
type ExecutionDispatch struct {
	Project ProjectKey
	Goal    GoalID
	Task    TaskID
	RunID   string
}

type ExecutionStopEvent struct {
	Target     ExecutionTarget
	Generation uint64
	Dispatches []ExecutionDispatch
}

func DispatchIdentity(q ExecutionRequest) ExecutionDispatch {
	return ExecutionDispatch{Project: q.Project, Goal: q.Goal, Task: q.Task, RunID: q.RunID}
}

// ObserveExecutionStops connects Flow's committed stop receipt to Bridge's
// transient cancellation registry. The observer must not call back into Flow.
func (r Root) ObserveExecutionStops(observer func(ExecutionStopEvent)) func() {
	if r.store == nil || observer == nil {
		return func() {}
	}
	r.store.stopMu.Lock()
	r.store.stopID++
	id := r.store.stopID
	if r.store.stopEvent == nil {
		r.store.stopEvent = make(map[uint64]func(ExecutionStopEvent))
	}
	r.store.stopEvent[id] = observer
	r.store.stopMu.Unlock()
	return func() {
		r.store.stopMu.Lock()
		delete(r.store.stopEvent, id)
		r.store.stopMu.Unlock()
	}
}

func (r Root) notifyExecutionStop(event ExecutionStopEvent) {
	r.store.stopMu.Lock()
	observers := make([]func(ExecutionStopEvent), 0, len(r.store.stopEvent))
	for _, observer := range r.store.stopEvent {
		observers = append(observers, observer)
	}
	r.store.stopMu.Unlock()
	for _, observer := range observers {
		observer(event)
	}
}

// ExecutionDispatchHeld authenticates the exact live dispatch before checking
// its durable self/ancestor hold. A replaced epoch or token is stale, not held.
func (r Root) ExecutionDispatchHeld(ctx context.Context, dispatch ExecutionDispatch) (held bool, err error) {
	if r.store == nil {
		return false, ErrRuntimeUnavailable
	}
	s := r.store
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return false, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var goal GoalID
	var task TaskID
	var stopped bool
	err = tx.QueryRowContext(ctx, `SELECT g.goal_id,g.task_id,EXISTS(SELECT 1 FROM flow_execution_stopped_dispatches d
  WHERE d.project=r.project AND d.run_id=r.id) FROM flow_execution_records r
 JOIN flow_workflows g ON g.project=r.project AND g.id=r.workflow_id
 WHERE r.project=? AND r.id=? AND r.state='running'`, dispatch.Project, dispatch.RunID).Scan(&goal, &task, &stopped)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrStaleRun
	}
	if err != nil {
		return false, err
	}
	if goal != dispatch.Goal || task != dispatch.Task {
		return false, ErrStaleRun
	}
	if stopped {
		return true, nil
	}
	return effectiveExecutionHold(ctx, tx, dispatch.Project, goal, task)
}
