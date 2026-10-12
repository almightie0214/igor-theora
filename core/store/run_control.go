package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
)

// RunControl is the single persisted, human-selected execution state.
type RunControl struct{ Mode, Target string }

const (
	ControlStopped  = "stopped"
	ControlRunning  = "running"
	ControlUntil    = "until"
	ControlDraining = "draining"
)

var (
	ErrControlTargetUnknown = errors.New("run control target is not registered")
	ErrControlTargetDone    = errors.New("run control target range is already finished")
)

func (s *Store) RunControl(ctx context.Context) (RunControl, error) {
	return readRunControl(ctx, s.db)
}

func readRunControl(ctx context.Context, db rowReader) (RunControl, error) {
	var c RunControl
	err := db.QueryRowContext(ctx, "SELECT mode,target FROM run_control WHERE id=1").Scan(&c.Mode, &c.Target)
	if errors.Is(err, sql.ErrNoRows) {
		return RunControl{Mode: ControlRunning}, nil
	}
	if err != nil {
		return c, fmt.Errorf("read run control: %w", err)
	}
	return c, nil
}

// SetRunControl validates and writes in one transaction. A non-nil from must
// match both fields; an absent row compares as running with an empty target.
func (s *Store) SetRunControl(ctx context.Context, c RunControl, from *RunControl) (changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin run control: %w", err)
	}
	defer rollback(tx, &err)
	// Acquire the SQLite writer lock before any read establishes a WAL snapshot.
	// Even with no row, this write statement serializes us with other Stores;
	// busy_timeout can wait here without a stale read-to-write upgrade.
	if _, err = tx.ExecContext(ctx, "UPDATE run_control SET id=id WHERE id=1"); err != nil {
		return false, fmt.Errorf("lock run control: %w", err)
	}
	if from != nil {
		current, err := readRunControl(ctx, tx)
		if err != nil {
			return false, err
		}
		if current != *from {
			return false, nil
		}
	}
	if err = validateRunControl(ctx, tx, c); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO run_control(id,mode,target) VALUES(1,?,?)
		ON CONFLICT(id) DO UPDATE SET mode=excluded.mode,target=excluded.target`, c.Mode, c.Target); err != nil {
		return false, fmt.Errorf("write run control: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return false, fmt.Errorf("commit run control: %w", err)
	}
	return true, nil
}

func validateRunControl(ctx context.Context, tx *sql.Tx, c RunControl) error {
	switch c.Mode {
	case ControlStopped, ControlRunning, ControlDraining:
		if c.Target != "" {
			return fmt.Errorf("run control %s requires an empty target", c.Mode)
		}
		return nil
	case ControlUntil:
		goal, task, hasTask := strings.Cut(c.Target, "/")
		if goal == "" || (hasTask && (task == "" || strings.Contains(task, "/"))) {
			return fmt.Errorf("run control until requires a Goal or Goal/Task target")
		}
		var exists bool
		var boundary, count int
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goals WHERE id=?),COALESCE(MAX(seq),0),COUNT(*)
			FROM tasks WHERE goal_id=? AND (?='' OR id=?)`, goal, goal, task, task).Scan(&exists, &boundary, &count)
		if err != nil {
			return fmt.Errorf("read run control boundary: %w", err)
		}
		if !exists || (hasTask && count == 0) {
			return ErrControlTargetUnknown
		}
		tasks, edges, err := controlGraph(ctx, tx)
		if err != nil {
			return err
		}
		if len(graph.UpTo(tasks, edges, boundary)) == 0 {
			return ErrControlTargetDone
		}
		return nil
	default:
		return fmt.Errorf("unknown run control mode %q", c.Mode)
	}
}

func controlGraph(ctx context.Context, tx *sql.Tx) ([]graph.Task, []graph.Edge, error) {
	rows, err := tx.QueryContext(ctx, "SELECT goal_id,id,COALESCE(seq,0),status,COALESCE(blocked_reason,'') FROM tasks")
	if err != nil {
		return nil, nil, fmt.Errorf("query run control tasks: %w", err)
	}
	var tasks []graph.Task
	for rows.Next() {
		var task graph.Task
		if err := rows.Scan(&task.GoalID, &task.ID, &task.Seq, &task.Status, &task.BlockedReason); err != nil {
			return nil, nil, errors.Join(fmt.Errorf("read run control task: %w", err), rows.Close())
		}
		tasks = append(tasks, task)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, nil, fmt.Errorf("read run control tasks: %w", err)
	}
	rows, err = tx.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges")
	if err != nil {
		return nil, nil, fmt.Errorf("query run control edges: %w", err)
	}
	var edges []graph.Edge
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return nil, nil, errors.Join(fmt.Errorf("read run control edge: %w", err), rows.Close())
		}
		edges = append(edges, edge)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, nil, fmt.Errorf("read run control edges: %w", err)
	}
	return tasks, edges, nil
}
