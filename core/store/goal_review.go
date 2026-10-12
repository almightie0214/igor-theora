package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// StartGoalReviewRun pins the published card atomically. Zero means not yet.
func (s *Store) StartGoalReviewRun(ctx context.Context, goal, task, designHash string, now time.Time) (id int64, design string, err error) {
	if task != "goal-review" || now.IsZero() {
		return 0, "", fmt.Errorf("invalid Goal review identity or start time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer rollback(tx, &err)
	var published string
	if err = tx.QueryRowContext(ctx, "SELECT design,design_published FROM goals WHERE id=?", goal).Scan(&design, &published); err != nil {
		return 0, "", err
	}
	if DesignHash(design) != designHash || published != designHash {
		return 0, "", nil
	}
	current, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task))
	if err != nil {
		return 0, "", err
	}
	missing, err := dependenciesMissing(ctx, tx, goal, task)
	if err != nil {
		return 0, "", err
	}
	if current.Status != graph.ReadyStatus || missing {
		return 0, "", nil
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND task_id=? AND stage='goal_review' AND (status='running' OR result IS NOT NULL))", goal, task).Scan(&exists); err != nil {
		return 0, "", err
	}
	if exists {
		return 0, "", nil
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES(?,?,0,0,'goal_review','running',?)", goal, task, timestamp(now))
	if err != nil {
		return 0, "", err
	}
	id, err = result.LastInsertId()
	if err != nil {
		return 0, "", err
	}
	err = tx.Commit()
	return id, design, err
}

func checkReviewDesign(ctx context.Context, tx *sql.Tx, old, goal graph.Goal) error {
	if old.Design == goal.Design {
		return nil
	}
	var started bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND stage='goal_review')", goal.ID).Scan(&started); err != nil {
		return err
	}
	if started {
		return &graph.SpecError{Rule: "design_fixed", Path: "$.design", Detail: "Goal review has started; close this Goal and register a new Goal to change design"}
	}
	return nil
}

// CompleteReviewedTask uses the same graph transition writer as merge completion.
func (s *Store) CompleteReviewedTask(ctx context.Context, goal, task, commit string, now time.Time) error {
	current, err := s.Task(ctx, graph.TaskRef{GoalID: goal, ID: task})
	if err != nil {
		return err
	}
	tr, err := graph.Next(current, graph.Event{Kind: graph.ReviewPassed, Commit: commit})
	if err != nil {
		return err
	}
	return s.ApplyTransition(ctx, graph.TaskRef{GoalID: goal, ID: task}, tr, now)
}

func (s *Store) RunningGoalReviewRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, "stage='goal_review' AND status='running'")
}
