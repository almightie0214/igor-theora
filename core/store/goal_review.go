package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ReviewTasks reports which of the given Task references have goal_review=1.
func (s *Store) ReviewTasks(ctx context.Context, refs []graph.TaskRef) (map[string]bool, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(refs)
	if err != nil {
		return nil, fmt.Errorf("encode review task refs: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.goal_id,t.id FROM json_each(?) r
	 CROSS JOIN tasks t ON t.goal_id=json_extract(r.value,'$.GoalID') AND t.id=json_extract(r.value,'$.ID')
	 WHERE t.goal_review=1 AND t.goal_id NOT IN `+reservedGoals, string(data))
	if err != nil {
		return nil, fmt.Errorf("query review tasks: %w", err)
	}
	defer rows.Close()
	review := map[string]bool{}
	for rows.Next() {
		var goal, id string
		if err := rows.Scan(&goal, &id); err != nil {
			return nil, fmt.Errorf("read review task: %w", err)
		}
		review[goal+"/"+id] = true
	}
	return review, rows.Err()
}

func (s *Store) StartGoalReviewRun(ctx context.Context, goal, task, designHash string, now time.Time) (id int64, design string, err error) {
	if goal == "" || task == "" || now.IsZero() {
		return 0, "", fmt.Errorf("invalid Goal review identity or start time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer rollback(tx, &err)
	current, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task))
	if err != nil {
		return 0, "", err
	}
	if !current.GoalReview {
		return 0, "", fmt.Errorf("invalid Goal review identity or start time")
	}
	if err = tx.QueryRowContext(ctx, "SELECT design FROM goals WHERE id=?", goal).Scan(&design); err != nil {
		return 0, "", err
	}
	if DesignHash(design) != designHash {
		return 0, "", nil
	}
	eligible, err := goalReviewEligible(ctx, tx, current)
	if err != nil || !eligible {
		return 0, "", err
	}
	id, err = insertGoalReviewRun(ctx, tx, current, now)
	if err != nil {
		return 0, "", err
	}
	err = tx.Commit()
	return id, design, err
}

// SetGoalReviewTouches filters under writer authority because goal update can
// narrow allowed while a review is running.
func (s *Store) SetGoalReviewTouches(ctx context.Context, goal, task string, files []string) (err error) {
	if goal == "" || task == "" {
		return fmt.Errorf("invalid Goal review identity")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	current, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task))
	if err != nil {
		return err
	}
	if !current.GoalReview {
		return fmt.Errorf("invalid Goal review identity")
	}
	if current.Status == graph.Done {
		return nil
	}
	touches := graph.ReviewTouches(files, current.Allowed)
	if len(touches) == 0 {
		return nil
	}
	data, err := encodeTaskPaths(touches)
	if err != nil {
		return fmt.Errorf("encode review touches: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE tasks SET touches=? WHERE goal_id=? AND id=?", string(data), goal, task); err != nil {
		return fmt.Errorf("write review touches: %w", err)
	}
	return tx.Commit()
}

func goalReviewEligible(ctx context.Context, tx *sql.Tx, current graph.Task) (bool, error) {
	var selected bool
	if err := tx.QueryRowContext(ctx, "SELECT execution_selected FROM tasks WHERE goal_id=? AND id=?", current.GoalID, current.ID).Scan(&selected); err != nil {
		return false, err
	}
	if !selected {
		return false, nil
	}
	if current.Status != graph.ReadyStatus && !(current.Status == graph.Paused && current.Attempt == 0) {
		return false, nil
	}
	missing, err := dependenciesMissing(ctx, tx, current.GoalID, current.ID)
	if err != nil || missing {
		return false, err
	}
	var exists bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND task_id=? AND stage='goal_review' AND (status='running' OR (status='succeeded' AND result IS NOT NULL)))", current.GoalID, current.ID).Scan(&exists)
	return !exists, err
}

func insertGoalReviewRun(ctx context.Context, tx *sql.Tx, task graph.Task, now time.Time) (int64, error) {
	if task.Status == graph.Paused {
		tr, err := graph.Next(task, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
		if err != nil {
			return 0, err
		}
		if err = applyTransition(ctx, tx, task, tr, now); err != nil {
			return 0, err
		}
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES(?,?,0,0,'goal_review','running',?)", task.GoalID, task.ID, timestamp(now))
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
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

// Records cleanup without releasing durable ownership.
// Collection or Reset decides paused versus ready from the stored selection before closing this run.
func (s *Store) InterruptGoalReviewRun(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE runs SET failure='interrupted',model=`+runModelSQL+` WHERE id=? AND stage='goal_review' AND attempt=0 AND status='running'`, id)
	return affected(res, err, "mark interrupted Goal review")
}

// Only after the owned review worker and cleanup finish. Keep the open run as ownership evidence until pause and close commit together.
// Neither lifecycle write changes the latest execution selection.
func (s *Store) StopGoalReviewRun(ctx context.Context, id int64, now time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", id))
	if err != nil {
		return err
	}
	if run.Stage != "goal_review" || run.Attempt != 0 || run.Status != "running" {
		return fmt.Errorf("run %d is not an open Goal review", id)
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", run.GoalID, run.TaskID))
	if err != nil {
		return err
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped, GoalReviewRunning: true})
	if err != nil {
		return err
	}
	if err = applyTransition(ctx, tx, task, tr, now); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE runs SET status='interrupted',failure='interrupted',result=NULL,finished_at=?,model=`+runModelSQL+` WHERE id=? AND status='running'`, timestamp(now), id)
	if err = affected(res, err, "stop Goal review run"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RunningGoalReviewRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, "stage='goal_review' AND status='running'")
}

// RecentGoalReviewRuns returns up to limit most recent goal_review runs, newest first.
func (s *Store) RecentGoalReviewRuns(ctx context.Context, ref graph.TaskRef, limit int) ([]Run, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+runColumns+" FROM runs WHERE goal_id=? AND task_id=? AND stage='goal_review' ORDER BY id DESC LIMIT ?", ref.GoalID, ref.ID, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent goal review runs: %w", err)
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// RecordGoalReviewStopNotice records one inbox failure_choice notice on a failed goal_review run, idempotently.
func (s *Store) RecordGoalReviewStopNotice(ctx context.Context, runID int64, at time.Time) (err error) {
	if runID <= 0 || at.IsZero() {
		return fmt.Errorf("goal review stop notice requires run and time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin goal review stop notice: %w", err)
	}
	defer rollback(tx, &err)
	var stage, status, failure string
	if err = tx.QueryRowContext(ctx, `SELECT stage,status,COALESCE(failure,'') FROM runs WHERE id=?`, runID).Scan(&stage, &status, &failure); err != nil {
		return fmt.Errorf("read goal review stop run: %w", err)
	}
	if stage != "goal_review" || status != "failed" || failure == "" {
		return fmt.Errorf("run %d is not a failed goal_review run", runID)
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE run_id=? AND kind='note'
 AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.failure_choice')='object' ELSE 0 END)`, runID).Scan(&exists); err != nil {
		return fmt.Errorf("check goal review stop notice: %w", err)
	}
	if exists {
		return nil
	}
	if err = writeFailureChoice(ctx, tx, runID, "goal_review_stopped", 0, false, at); err != nil {
		return err
	}
	return tx.Commit()
}
