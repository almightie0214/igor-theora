package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ExecutionControl distinguishes an old read-only project from a prepared (0)
// or activated (1) project. An absent control row remains contract 0.
type ExecutionControl struct {
	Supported  bool
	Contract   int
	AutoStart  bool
	Generation int64
}

// TaskExecution is separate from the board columns, which also read old DBs.
// GoalReviewRunID identifies a live, slot-free attempt 0 review, not an attempt.
type TaskExecution struct {
	Selected                                       bool
	Generation, FirstRequestOrder, GoalReviewRunID int64
}

var ErrExecutionSchemaUnsupported = errors.New("database does not support execution state")

func (s *Store) ExecutionControl(ctx context.Context) (ExecutionControl, error) {
	var c ExecutionControl
	var columns int
	err := s.db.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name IN ('execution_selected','command_generation'))+
 (SELECT COUNT(*) FROM pragma_table_info('goals') WHERE name='first_request_order')+
 (SELECT COUNT(*) FROM pragma_table_info('run_control') WHERE name IN ('execution_contract','auto_start','command_generation'))`).Scan(&columns)
	if err != nil {
		return c, fmt.Errorf("inspect execution columns: %w", err)
	}
	if columns != 6 {
		return c, nil
	}
	c.Supported = true
	err = s.db.QueryRowContext(ctx, "SELECT execution_contract,auto_start,command_generation FROM run_control WHERE id=1").Scan(&c.Contract, &c.AutoStart, &c.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("read execution control: %w", err)
	}
	return c, nil
}

// ResetExecution is a manual parent cold start, not child replacement. It
// clears intent and pauses running comparisons, retaining request order, existing
// paused state, attempts and runs. Writer authority invalidates stale UI commands.
// It deliberately cannot activate contract 0.
func (s *Store) ResetExecution(ctx context.Context) (int64, error) {
	return s.resetExecution(ctx, false)
}

// ActivateExecution is only called by a supported cold parent holding the child
// lock. VACUUM INTO includes committed WAL data; a failed transition keeps this
// independent backup and rolls back every activation/reset write.
func (s *Store) ActivateExecution(ctx context.Context, backup string) (int64, error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 0, err
	}
	if !control.Supported || control.Contract != 0 {
		return 0, ErrExecutionSchemaUnsupported
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", backup); err != nil {
		return 0, fmt.Errorf("backup execution database: %w", err)
	}
	return s.resetExecution(ctx, true)
}

func (s *Store) resetExecution(ctx context.Context, activate bool) (generation int64, err error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 0, err
	}
	if !control.Supported {
		return 0, ErrExecutionSchemaUnsupported
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin execution reset: %w", err)
	}
	defer rollback(tx, &err)
	if activate {
		// First write owns the decision; only a prepared contract may advance.
		result, failure := tx.ExecContext(ctx, `INSERT INTO run_control(id,mode,target,execution_contract) VALUES(1,'stopped','',1)
			ON CONFLICT(id) DO UPDATE SET execution_contract=1,mode='stopped',target='' WHERE execution_contract=0`)
		if failure != nil {
			return 0, fmt.Errorf("activate execution contract: %w", failure)
		}
		count, failure := result.RowsAffected()
		if failure != nil || count != 1 {
			return 0, errors.Join(ErrExecutionSchemaUnsupported, failure)
		}
	}
	generation, err = lockExecutionRequest(ctx, tx, control.Generation)
	if err != nil {
		return generation, err
	}
	if err = pauseColdComparisons(ctx, tx); err != nil {
		return 0, err
	}
	generation++
	if _, err = tx.ExecContext(ctx, `UPDATE tasks SET execution_selected=0,command_generation=?
		WHERE goal_id NOT IN `+reservedGoals, generation); err != nil {
		return 0, fmt.Errorf("reset task execution: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE goals SET stopped=1 WHERE id IN (SELECT goal_id FROM tasks WHERE compare<>'')"); err != nil {
		return 0, fmt.Errorf("reset comparison execution: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE run_control SET auto_start=0,command_generation=? WHERE id=1", generation); err != nil {
		return 0, fmt.Errorf("reset execution control: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit execution reset: %w", err)
	}
	return generation, nil
}

// A comparison stop normally drains running arms, including after a child
// replacement. Only a manual cold start pauses them, so the engine's running
// continuation exception cannot dispatch them until a comparison-only start.
// Keep the attempt, runs, events and worktree for the existing paused entry.
func pauseColdComparisons(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE compare<>'' AND status='running'")
	if err != nil {
		return fmt.Errorf("read cold comparisons: %w", err)
	}
	defer rows.Close()
	var tasks []graph.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return err
		}
		tasks = append(tasks, task)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	now := time.Now()
	for _, task := range tasks {
		tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped})
		if err != nil {
			return err
		}
		if err := applyTransition(ctx, tx, task, tr, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) TaskExecution(ctx context.Context, ref graph.TaskRef) (TaskExecution, error) {
	var state TaskExecution
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return state, err
	}
	if !control.Supported {
		return state, ErrExecutionSchemaUnsupported
	}
	err = s.db.QueryRowContext(ctx, `SELECT t.execution_selected,t.command_generation,g.first_request_order,
 COALESCE((SELECT MAX(r.id) FROM runs r WHERE r.goal_id=t.goal_id AND r.task_id=t.id
 AND t.id='goal-review' AND r.stage='goal_review' AND r.attempt=0 AND r.status='running'),0)
 FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE t.goal_id=? AND t.id=?`, ref.GoalID, ref.ID).Scan(&state.Selected, &state.Generation, &state.FirstRequestOrder, &state.GoalReviewRunID)
	if errors.Is(err, sql.ErrNoRows) {
		return state, ErrTaskNotFound
	}
	if err != nil {
		return state, fmt.Errorf("read task execution: %w", err)
	}
	return state, nil
}

func executionEvents(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition, dependenciesDone bool) ([]graph.Event, error) {
	if tr.To != graph.Paused && task.Status != graph.Paused {
		return nil, nil
	}
	var contract int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT execution_contract FROM run_control WHERE id=1),0)").Scan(&contract); err != nil {
		return nil, fmt.Errorf("read transition contract: %w", err)
	}
	if contract != 1 {
		return nil, fmt.Errorf("paused requires execution contract 1: %w", graph.ErrTransitionNotAllowed)
	}
	var background bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND task_id=? AND stage='goal_review' AND attempt=0 AND status='running')`, task.GoalID, task.ID).Scan(&background); err != nil {
		return nil, fmt.Errorf("read transition Goal review: %w", err)
	}
	return []graph.Event{{Kind: graph.UserStopped, GoalReviewRunning: background}, {Kind: graph.ExecutionStarted, AllDependenciesDone: dependenciesDone}}, nil
}

// No activation or status backfill happens here. All six columns and the CHECK
// expansion commit together under writer authority, even for concurrent opens.
func ensureExecutionSchema(db *sql.DB) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("execution schema connection: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer func() {
		_, failure := conn.ExecContext(ctx, "PRAGMA foreign_keys=ON")
		err = errors.Join(err, failure)
	}()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_, failure := conn.ExecContext(ctx, "ROLLBACK")
			err = errors.Join(err, failure)
		}
	}()
	if err = addExecutionColumns(ctx, conn); err != nil {
		return err
	}
	if err = expandTaskStatus(ctx, conn); err != nil {
		return fmt.Errorf("expand task status: %w", err)
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

func addExecutionColumns(ctx context.Context, conn *sql.Conn) error {
	for _, column := range []struct{ table, name, domain string }{
		{"goals", "first_request_order", "first_request_order >= 0"},
		{"tasks", "execution_selected", "execution_selected IN (0,1)"},
		{"tasks", "command_generation", "command_generation >= 0"},
		{"run_control", "execution_contract", "execution_contract IN (0,1)"},
		{"run_control", "auto_start", "auto_start IN (0,1)"},
		{"run_control", "command_generation", "command_generation >= 0"},
	} {
		var found bool
		if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)", column.table, column.name).Scan(&found); err != nil {
			return err
		}
		if found {
			continue
		}
		if _, err := conn.ExecContext(ctx, "ALTER TABLE "+column.table+" ADD COLUMN "+column.name+" INTEGER NOT NULL DEFAULT 0 CHECK ("+column.domain+")"); err != nil {
			return err
		}
	}
	return nil
}

// Reuse the stored definition and column order, retaining appended columns,
// rowids, indexes and triggers. Only the status IN list is expanded.
func expandTaskStatus(ctx context.Context, conn *sql.Conn) error {
	var definition string
	if err := conn.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type='table' AND name='tasks'").Scan(&definition); err != nil {
		return err
	}
	pattern := regexp.MustCompile(`(?is)\bstatus\s+IN\s*\(([^)]*)\)`)
	match := pattern.FindStringSubmatch(definition)
	if match == nil {
		return fmt.Errorf("tasks status CHECK is missing")
	}
	for _, value := range strings.Split(match[1], ",") {
		if strings.TrimSpace(value) == "'paused'" {
			return nil
		}
	}
	definition = strings.Replace(definition, match[0], "status IN ("+match[1]+",'paused')", 1)
	rows, err := conn.QueryContext(ctx, "SELECT sql FROM sqlite_master WHERE tbl_name='tasks' AND type IN ('index','trigger') AND sql IS NOT NULL ORDER BY name")
	if err != nil {
		return err
	}
	var objects []string
	for rows.Next() {
		var statement string
		if err := rows.Scan(&statement); err != nil {
			return errors.Join(err, rows.Close())
		}
		objects = append(objects, statement)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var columns string
	if err := conn.QueryRowContext(ctx, `SELECT group_concat('"'||replace(name,'"','""')||'"',',') FROM pragma_table_info('tasks')`).Scan(&columns); err != nil {
		return err
	}
	statements := []string{
		"CREATE TABLE tasks_next " + definition[strings.Index(definition, "("):],
		"INSERT INTO tasks_next(rowid," + columns + ") SELECT rowid," + columns + " FROM tasks",
		"DROP TABLE tasks", "ALTER TABLE tasks_next RENAME TO tasks",
	}
	for _, statement := range append(statements, objects...) {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	rows, err = conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	invalid := rows.Next()
	err = errors.Join(rows.Err(), rows.Close())
	if invalid {
		return errors.Join(fmt.Errorf("execution schema has foreign key violations"), err)
	}
	return err
}
