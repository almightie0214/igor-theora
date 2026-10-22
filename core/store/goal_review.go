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
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 0, "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer rollback(tx, &err)
	// Serialize selection and admission before reading either snapshot.
	if _, err = tx.ExecContext(ctx, "UPDATE tasks SET updated_at=updated_at WHERE goal_id=? AND id=?", goal, task); err != nil {
		return 0, "", err
	}
	var published string
	if err = tx.QueryRowContext(ctx, "SELECT design,design_published FROM goals WHERE id=?", goal).Scan(&design, &published); err != nil {
		return 0, "", err
	}
	if DesignHash(design) != designHash || published != designHash {
		return 0, "", nil
	}
	current, eligible, err := goalReviewCandidate(ctx, tx, goal, task, control.Supported)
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
	if task != "goal-review" {
		return fmt.Errorf("invalid Goal review identity")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	// Take writer authority before reading the allowed snapshot that filters files.
	if _, err = tx.ExecContext(ctx, "UPDATE tasks SET updated_at=updated_at WHERE goal_id=? AND id=?", goal, task); err != nil {
		return err
	}
	current, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task))
	if err != nil {
		return err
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

func goalReviewCandidate(ctx context.Context, tx *sql.Tx, goal, task string, supported bool) (graph.Task, bool, error) {
	current, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", goal, task))
	if err != nil {
		return current, false, err
	}
	var contract int
	var selected bool
	if supported {
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT execution_contract FROM run_control WHERE id=1),0),execution_selected FROM tasks WHERE goal_id=? AND id=?", goal, task).Scan(&contract, &selected); err != nil {
			return current, false, err
		}
	}
	if contract == 1 && !selected {
		return current, false, nil
	}
	if current.Status != graph.ReadyStatus && !(contract == 1 && current.Status == graph.Paused && current.Attempt == 0) {
		return current, false, nil
	}
	missing, err := dependenciesMissing(ctx, tx, goal, task)
	if err != nil || missing {
		return current, false, err
	}
	var exists bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND task_id=? AND stage='goal_review' AND (status='running' OR result IS NOT NULL))", goal, task).Scan(&exists)
	return current, !exists, err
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

// InterruptGoalReviewRun records completed snapshot cleanup and usage without
// releasing durable ownership. Collection or Reset decides paused versus ready
// from the stored execution selection before closing this interrupted run.
func (s *Store) InterruptGoalReviewRun(ctx context.Context, id int64, usage Usage) error {
	if err := checkRunFinish("interrupted", graph.Interrupted, usage); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE runs SET failure='interrupted',input_tokens=?,output_tokens=?,cached_input_tokens=?,model=`+runModelSQL+` WHERE id=? AND stage='goal_review' AND attempt=0 AND status='running'`, usage.Input, usage.Output, usage.CachedInput, id)
	return affected(res, err, "mark interrupted Goal review")
}

// StopGoalReviewRun is called only after the owned review worker and cleanup
// finish. Keep the open run as ownership evidence until pause and close commit
// together; neither lifecycle write changes the latest execution selection.
func (s *Store) StopGoalReviewRun(ctx context.Context, id int64, usage Usage, now time.Time) (err error) {
	if err = checkRunFinish("interrupted", graph.Interrupted, usage); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status=status WHERE id=?", id); err != nil {
		return err
	}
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
	res, err := tx.ExecContext(ctx, `UPDATE runs SET status='interrupted',failure='interrupted',result=NULL,input_tokens=?,output_tokens=?,cached_input_tokens=?,finished_at=?,model=`+runModelSQL+` WHERE id=? AND status='running'`, usage.Input, usage.Output, usage.CachedInput, timestamp(now), id)
	if err = affected(res, err, "stop Goal review run"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RunningGoalReviewRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, "stage='goal_review' AND status='running'")
}
