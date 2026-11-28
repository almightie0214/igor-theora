package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// A compare-and-write command, not a registration or an attempt; a stale generation is refreshed by the caller, never retried against a newer snapshot.
type ExecutionRequest struct {
	Scope, Action, Target string
	Targets               []string
	ExpectedGeneration    int64
}

var (
	ErrExecutionGeneration   = errors.New("execution command generation changed")
	ErrExecutionSequenceFull = errors.New("execution sequence is exhausted")
	ErrExecutionTargetEnded  = graph.ErrExecutionTargetEnded
)

// Selection does not dispatch or cancel jobs.
// The returned generation is current even on a generation mismatch.
func (s *Store) SelectExecution(ctx context.Context, request ExecutionRequest) (int64, error) {
	return s.executionSelection(ctx, request, true)
}

// Same snapshot and generation, without saving selection or lifecycle, so a console can start a waiting parent first.
func (s *Store) CheckExecution(ctx context.Context, request ExecutionRequest) error {
	_, err := s.executionSelection(ctx, request, false)
	return err
}

func (s *Store) executionSelection(ctx context.Context, request ExecutionRequest, apply bool) (generation int64, err error) {
	if (request.Action != "start" && request.Action != "stop" && request.Action != "restart") || (request.Action == "restart" && request.Scope != "task") {
		return 0, fmt.Errorf("invalid execution action %q", request.Action)
	}
	if request.ExpectedGeneration < 0 {
		return 0, fmt.Errorf("negative expected execution generation")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: !apply})
	if err != nil {
		return 0, fmt.Errorf("begin execution selection: %w", err)
	}
	defer rollback(tx, &err)
	generation, err = executionSelectionTx(ctx, tx, request, apply)
	if err != nil || !apply {
		return generation, err
	}
	if err = tx.Commit(); err != nil {
		return generation, fmt.Errorf("commit execution selection: %w", err)
	}
	return generation + 1, nil
}

func executionSelectionTx(ctx context.Context, tx *sql.Tx, request ExecutionRequest, apply bool) (int64, error) {
	generation, err := lockExecutionRequest(ctx, tx, request.ExpectedGeneration)
	if err != nil {
		return generation, err
	}
	tasks, edges, err := executionSnapshot(ctx, tx)
	if err != nil {
		return generation, err
	}
	targets, err := request.targets()
	if err != nil {
		return generation, err
	}
	start := request.Action != "stop"
	refs, err := graph.ExecutionScope(tasks, edges, request.Scope, targets, start)
	if err != nil {
		return generation, err
	}
	var checkCancels []CheckRequest
	if request.Scope != "project" && len(refs) == 0 {
		if request.Scope == "goal" && request.Action == "stop" {
			checkCancels, err = pendingChecksForGoalTx(ctx, tx, request.Target)
			if err != nil {
				return generation, err
			}
		}
		if len(checkCancels) == 0 {
			return generation, ErrExecutionTargetEnded
		}
	}
	if !apply {
		return generation, nil
	}
	if err = writeCheckCancels(ctx, tx, checkCancels); err != nil {
		return generation, err
	}
	if err = writeExecutionSelection(ctx, tx, request, refs, generation+1); err != nil {
		return generation, err
	}
	return generation, nil
}

func writeCheckCancels(ctx context.Context, tx *sql.Tx, checkCancels []CheckRequest) error {
	if len(checkCancels) == 0 {
		return nil
	}
	at := timestamp(time.Now())
	for _, check := range checkCancels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO landing_check_cancels(request_seq,goal_id,at) VALUES(?,?,?)`, check.Seq, check.GoalID, at); err != nil {
			return fmt.Errorf("write landing check cancel: %w", err)
		}
	}
	return nil
}

func (request ExecutionRequest) targets() ([]string, error) {
	if request.Scope == "tasks" {
		if request.Target != "" {
			return nil, fmt.Errorf("task list scope does not accept a scalar target")
		}
		return request.Targets, nil
	}
	if request.Targets != nil {
		return nil, fmt.Errorf("scalar scope does not accept a target list")
	}
	if request.Scope == "project" && request.Target == "" {
		return nil, nil
	}
	return []string{request.Target}, nil
}

func writeExecutionSelection(ctx context.Context, tx *sql.Tx, request ExecutionRequest, refs []graph.TaskRef, generation int64) error {
	start := request.Action != "stop"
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

// Affects only future registrations and shares the command generation; turning it off never deselects work.
func (s *Store) SetExecutionAutoStart(ctx context.Context, enabled bool, expected int64) (generation int64, err error) {
	if expected < 0 {
		return 0, fmt.Errorf("negative expected execution generation")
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

// insertTask already holds the writer lock; never expand to prerequisites or existing Tasks, including a selected Goal review's new inputs.
func selectRegisteredTask(ctx context.Context, tx *sql.Tx, task graph.Task) error {
	if task.Compare != "" || ReservedGoal(task.GoalID) {
		return nil
	}
	var compare bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT compare FROM goals WHERE id=?),0)`, task.GoalID).Scan(&compare); err != nil {
		return fmt.Errorf("read registration compare flag: %w", err)
	}
	if compare {
		return nil
	}
	var enabled bool
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT auto_start FROM run_control WHERE id=1),0),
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

const compareUnfinished = `goal_id=? AND compare<>'' AND status<>'done'
	AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: ')`

func selectCompareGoal(ctx context.Context, tx *sql.Tx, goal string, stopped, changed bool) (bool, error) {
	var mismatch bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE `+compareUnfinished+` AND execution_selected<>?)`, goal, !stopped).Scan(&mismatch); err != nil {
		return false, fmt.Errorf("check comparison selection: %w", err)
	}
	if !changed && !mismatch {
		return false, nil
	}
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT command_generation FROM run_control WHERE id=1),0)`).Scan(&generation); err != nil {
		return false, fmt.Errorf("read comparison generation: %w", err)
	}
	if _, err := lockExecutionRequest(ctx, tx, generation); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET execution_selected=?,command_generation=? WHERE `+compareUnfinished, !stopped, generation+1, goal); err != nil {
		return false, fmt.Errorf("write comparison selection: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE run_control SET command_generation=? WHERE id=1", generation+1); err != nil {
		return false, fmt.Errorf("write comparison generation: %w", err)
	}
	return true, nil
}

func lockExecutionRequest(ctx context.Context, tx *sql.Tx, expected int64) (int64, error) {
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT command_generation FROM run_control WHERE id=1),0)`).Scan(&generation); err != nil {
		return 0, fmt.Errorf("read execution generation: %w", err)
	}
	if generation != expected {
		return generation, ErrExecutionGeneration
	}
	if generation == math.MaxInt64 {
		return generation, ErrExecutionSequenceFull
	}
	return generation, nil
}

func clearReopenedSelection(ctx context.Context, tx *sql.Tx, task graph.Task) error {
	var generation int64
	if err := tx.QueryRowContext(ctx, "SELECT command_generation FROM run_control WHERE id=1").Scan(&generation); err != nil {
		return fmt.Errorf("read reopen generation: %w", err)
	}
	if _, err := lockExecutionRequest(ctx, tx, generation); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE tasks SET execution_selected=0,command_generation=? WHERE goal_id=? AND id=?", generation+1, task.GoalID, task.ID)
	if err := affected(result, err, "clear reopened selection"); err != nil {
		return err
	}
	result, err = tx.ExecContext(ctx, "UPDATE run_control SET command_generation=? WHERE id=1", generation+1)
	return affected(result, err, "write reopen generation")
}

func executionSnapshot(ctx context.Context, tx *sql.Tx) ([]graph.Task, []graph.Edge, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE compare='' AND goal_id IN (SELECT id FROM goals WHERE compare=0 AND id NOT IN "+reservedGoals+") ORDER BY seq,goal_id,id")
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
