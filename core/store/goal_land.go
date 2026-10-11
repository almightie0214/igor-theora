package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// AddTask inserts one task into an existing goal in a single transaction.
// The stored status is ready. A goal with a landed commit is rejected.
func (s *Store) AddTask(ctx context.Context, goal string, task graph.Task) (err error) {
	if err = prepareAddedTask(goal, &task); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin add task: %w", err)
	}
	defer rollback(tx, &err)
	if err = rejectLandedGoal(ctx, tx, goal); err != nil {
		return err
	}
	if err = insertReadyTask(ctx, tx, task, time.Now()); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit add task: %w", err)
	}
	return nil
}

func prepareAddedTask(goal string, task *graph.Task) error {
	if goal == "" || task.ID == "" || task.Title == "" || task.Spec == "" {
		return fmt.Errorf("add task: goal, id, title, and spec are required")
	}
	if task.GoalID != "" && task.GoalID != goal {
		return fmt.Errorf("task %s belongs to a different goal", task.ID)
	}
	if len(task.Touches) == 0 {
		return &graph.SpecError{Rule: "touches_required", Path: "$.touches", Detail: "at least one path is required"}
	}
	task.GoalID = goal
	task.Status = graph.ReadyStatus
	task.Attempt = 0
	task.BlockedReason = ""
	task.MergedCommit = ""
	return nil
}

func rejectLandedGoal(ctx context.Context, tx *sql.Tx, goal string) error {
	var landed string
	err := tx.QueryRowContext(ctx, "SELECT landed_commit FROM goals WHERE id=?", goal).Scan(&landed)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("add task: %w", ErrGoalNotFound)
	}
	if err != nil {
		return fmt.Errorf("read goal for task: %w", err)
	}
	return landedGoalError(landed)
}

func landedGoalError(commit string) error {
	if commit == "" {
		return nil
	}
	return &graph.SpecError{Rule: "goal_landed", Path: "$.id", Detail: "landed goal changes are not allowed"}
}

func insertReadyTask(ctx context.Context, tx *sql.Tx, task graph.Task, now time.Time) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM tasks WHERE goal_id=? AND id=?)", task.GoalID, task.ID).Scan(&exists); err != nil {
		return fmt.Errorf("check task %s: %w", task.ID, err)
	}
	if exists {
		return fmt.Errorf("add task %s/%s: task already registered", task.GoalID, task.ID)
	}
	touches := task.Touches
	if touches == nil {
		touches = []string{}
	}
	data, err := json.Marshal(touches)
	if err != nil {
		return fmt.Errorf("encode touches: %w", err)
	}
	at := timestamp(now)
	_, err = tx.ExecContext(ctx, `INSERT INTO tasks(goal_id,id,title,spec,touches,status,attempt,blocked_reason,merged_commit,seq,created_at,updated_at)
		SELECT ?,?,?,?,?,?,?,NULL,NULL,COALESCE(MAX(seq),0)+1,?,? FROM tasks`,
		task.GoalID, task.ID, task.Title, task.Spec, string(data), graph.ReadyStatus, 0, at, at)
	if err != nil {
		return fmt.Errorf("insert task %s: %w", task.ID, err)
	}
	return nil
}
