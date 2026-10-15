package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ExecutionRequest is a compare-and-write command, not a registration or an
// attempt. A stale ExpectedGeneration must be refreshed by the caller, never
// automatically retried against a newer snapshot (including retransmissions).
type ExecutionRequest struct {
	Scope, Action, Target string
	ExpectedGeneration    int64
}

var (
	ErrExecutionContractInactive = errors.New("execution selection requires contract 1")
	ErrExecutionGeneration       = errors.New("execution command generation changed")
	ErrExecutionSequenceFull     = errors.New("execution sequence is exhausted")
	ErrExecutionTargetEnded      = errors.New("execution target has no unfinished project tasks")
)

// SelectExecution atomically fixes the scope, selection, per-task command
// generation and first Goal request order. It does not dispatch or cancel jobs,
// change lifecycle fields, or expose an operational command under contract 0.
// The returned generation is current even on a generation mismatch.
func (s *Store) SelectExecution(ctx context.Context, request ExecutionRequest) (int64, error) {
	return s.executionSelection(ctx, request, true)
}

// CheckExecution validates the same request-time snapshot and generation without
// saving selection. A console may then start a waiting parent before applying it.
func (s *Store) CheckExecution(ctx context.Context, request ExecutionRequest) error {
	_, err := s.executionSelection(ctx, request, false)
	return err
}

func (s *Store) executionSelection(ctx context.Context, request ExecutionRequest, apply bool) (generation int64, err error) {
	if request.Action != "start" && request.Action != "stop" {
		return 0, fmt.Errorf("invalid execution action %q", request.Action)
	}
	if request.ExpectedGeneration < 0 {
		return 0, fmt.Errorf("negative expected execution generation")
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 0, err
	}
	if !control.Supported {
		return 0, ErrExecutionSchemaUnsupported
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin execution selection: %w", err)
	}
	defer rollback(tx, &err)
	generation, err = lockExecutionRequest(ctx, tx, request.ExpectedGeneration)
	if err != nil {
		return generation, err
	}
	tasks, edges, err := executionSnapshot(ctx, tx)
	if err != nil {
		return generation, err
	}
	start := request.Action == "start"
	refs, err := graph.ExecutionScope(tasks, edges, request.Scope, request.Target, start)
	if err != nil {
		return generation, err
	}
	if request.Scope != "project" && len(refs) == 0 {
		return generation, ErrExecutionTargetEnded
	}
	if !apply {
		return generation, nil
	}
	if err = writeExecutionSelection(ctx, tx, request, refs, generation+1); err != nil {
		return generation, err
	}
	if err = tx.Commit(); err != nil {
		return generation, fmt.Errorf("commit execution selection: %w", err)
	}
	return generation + 1, nil
}

func writeExecutionSelection(ctx context.Context, tx *sql.Tx, request ExecutionRequest, refs []graph.TaskRef, generation int64) error {
	start := request.Action == "start"
	if start {
		if err := executionOrder(ctx, tx, refs); err != nil {
			return err
		}
	}
	for _, ref := range refs {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET execution_selected=?,command_generation=? WHERE goal_id=? AND id=?", start, generation, ref.GoalID, ref.ID); err != nil {
			return fmt.Errorf("write task selection: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE run_control SET command_generation=?,
		auto_start=CASE WHEN ? THEN 0 ELSE auto_start END WHERE id=1`, generation, !start && request.Scope == "project"); err != nil {
		return fmt.Errorf("write execution generation: %w", err)
	}
	return nil
}

// SetExecutionAutoStart affects only future registrations. It shares the command
// generation with explicit selection; turning it off never deselects work.
func (s *Store) SetExecutionAutoStart(ctx context.Context, enabled bool, expected int64) (generation int64, err error) {
	if expected < 0 {
		return 0, fmt.Errorf("negative expected execution generation")
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 0, err
	}
	if !control.Supported {
		return 0, ErrExecutionSchemaUnsupported
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin auto start: %w", err)
	}
	defer rollback(tx, &err)
	generation, err = lockExecutionRequest(ctx, tx, expected)
	if err != nil {
		return generation, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE run_control SET auto_start=?,command_generation=? WHERE id=1", enabled, generation+1); err != nil {
		return generation, fmt.Errorf("write auto start: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return generation, fmt.Errorf("commit auto start: %w", err)
	}
	return generation + 1, nil
}

// insertTask already owns the writer lock. Never expand to prerequisites or
// existing Tasks, including a previously selected Goal review's new inputs.
func selectRegisteredTask(ctx context.Context, tx *sql.Tx, task graph.Task) error {
	if task.Compare != "" || strings.HasPrefix(task.GoalID, "theora-") {
		return nil
	}
	var enabled bool
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT execution_contract=1 AND auto_start=1 FROM run_control WHERE id=1),0),
		COALESCE((SELECT command_generation FROM run_control WHERE id=1),0)`).Scan(&enabled, &generation); err != nil {
		return fmt.Errorf("read registration auto start: %w", err)
	}
	if !enabled {
		return nil
	}
	refs := []graph.TaskRef{{GoalID: task.GoalID, ID: task.ID}}
	if err := executionOrder(ctx, tx, refs); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET execution_selected=1,command_generation=? WHERE goal_id=? AND id=?", generation, task.GoalID, task.ID); err != nil {
		return fmt.Errorf("select registered task: %w", err)
	}
	return nil
}

// The existing comparison Goal adapter alone changes comparison intent. Its
// stopped flag remains the UI/admission switch; in-flight pairs still finish.
func selectCompareGoal(ctx context.Context, tx *sql.Tx, goal string, stopped bool) error {
	var contract int
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT execution_contract FROM run_control WHERE id=1),0),
		COALESCE((SELECT command_generation FROM run_control WHERE id=1),0)`).Scan(&contract, &generation); err != nil {
		return fmt.Errorf("read comparison contract: %w", err)
	}
	if contract != 1 {
		return nil
	}
	if _, err := lockExecutionRequest(ctx, tx, generation); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET execution_selected=?,command_generation=? WHERE goal_id=? AND compare<>''
		AND status<>'done' AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: ')`, !stopped, generation+1, goal); err != nil {
		return fmt.Errorf("write comparison selection: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE run_control SET command_generation=? WHERE id=1", generation+1); err != nil {
		return fmt.Errorf("write comparison generation: %w", err)
	}
	return nil
}

// Writer authority precedes every snapshot read, also with independent Stores.
func lockExecutionRequest(ctx context.Context, tx *sql.Tx, expected int64) (int64, error) {
	if _, err := tx.ExecContext(ctx, "UPDATE run_control SET id=id WHERE id=1"); err != nil {
		return 0, fmt.Errorf("lock execution selection: %w", err)
	}
	var contract int
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT execution_contract FROM run_control WHERE id=1),0),
		COALESCE((SELECT command_generation FROM run_control WHERE id=1),0)`).Scan(&contract, &generation); err != nil {
		return 0, fmt.Errorf("read execution generation: %w", err)
	}
	if contract != 1 {
		return generation, ErrExecutionContractInactive
	}
	if generation != expected {
		return generation, ErrExecutionGeneration
	}
	if generation == math.MaxInt64 {
		return generation, ErrExecutionSequenceFull
	}
	return generation, nil
}

func executionSnapshot(ctx context.Context, tx *sql.Tx) ([]graph.Task, []graph.Edge, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE compare='' AND goal_id NOT IN "+reservedGoals+" ORDER BY seq,goal_id,id")
	if err != nil {
		return nil, nil, fmt.Errorf("query execution tasks: %w", err)
	}
	var tasks []graph.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, nil, errors.Join(err, rows.Close())
		}
		tasks = append(tasks, task)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, nil, fmt.Errorf("read execution tasks: %w", err)
	}
	rows, err = tx.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges")
	if err != nil {
		return nil, nil, fmt.Errorf("query execution edges: %w", err)
	}
	var edges []graph.Edge
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return nil, nil, errors.Join(err, rows.Close())
		}
		edges = append(edges, edge)
	}
	return tasks, edges, errors.Join(rows.Err(), rows.Close())
}

func executionOrder(ctx context.Context, tx *sql.Tx, refs []graph.TaskRef) error {
	chosen := make(map[string]bool)
	for _, ref := range refs {
		chosen[ref.GoalID] = true
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM goals WHERE first_request_order=0 ORDER BY seq,id")
	if err != nil {
		return fmt.Errorf("query unrequested goals: %w", err)
	}
	var goals []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return errors.Join(err, rows.Close())
		}
		if chosen[id] {
			goals = append(goals, id)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("read unrequested goals: %w", err)
	}
	var last int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(first_request_order),0) FROM goals").Scan(&last); err != nil {
		return fmt.Errorf("read first request order: %w", err)
	}
	for _, id := range goals {
		if last == math.MaxInt64 {
			return ErrExecutionSequenceFull
		}
		last++
		if _, err := tx.ExecContext(ctx, "UPDATE goals SET first_request_order=? WHERE id=? AND first_request_order=0", last, id); err != nil {
			return fmt.Errorf("write first request order: %w", err)
		}
	}
	return nil
}
