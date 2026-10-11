package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// MarkGoalLanded orders accepted design updates and landing atomically.
// A newer design leaves the Goal unlanded for another validation.
func (s *Store) MarkGoalLanded(ctx context.Context, goal, commit, design string) error {
	if commit == "" {
		return fmt.Errorf("landed commit is empty")
	}
	res, err := s.db.ExecContext(ctx, "UPDATE goals SET landed_commit=? WHERE id=? AND design=? AND landed_commit=''", commit, goal, design)
	return affected(res, err, "mark Goal landed")
}

// LatestGoalMergedTask selects by the recorded commits' ancestry, not Task
// registration, run start order or second-resolution timestamps. The caller
// supplies the ancestry operation; store does not own repository access.
func (s *Store) LatestGoalMergedTask(ctx context.Context, goal string, precedes func(context.Context, string, string) (bool, error)) (graph.Task, time.Time, error) {
	tasks, err := s.tasks(ctx, "goal_id=? AND merged_commit IS NOT NULL", goal)
	if err != nil {
		return graph.Task{}, time.Time{}, err
	}
	if len(tasks) == 0 {
		return graph.Task{}, time.Time{}, ErrTaskNotFound
	}
	latest := tasks[0]
	for _, task := range tasks[1:] {
		if task.MergedCommit == latest.MergedCommit {
			continue
		}
		before, err := precedes(ctx, latest.MergedCommit, task.MergedCommit)
		if err != nil {
			return graph.Task{}, time.Time{}, err
		}
		if before {
			latest = task
			continue
		}
		before, err = precedes(ctx, task.MergedCommit, latest.MergedCommit)
		if err != nil {
			return graph.Task{}, time.Time{}, err
		}
		if !before {
			return graph.Task{}, time.Time{}, fmt.Errorf("Goal %s merged commits have divergent histories", goal)
		}
	}
	var at string
	if err := s.db.QueryRowContext(ctx, "SELECT updated_at FROM tasks WHERE goal_id=? AND id=?", goal, latest.ID).Scan(&at); err != nil {
		return graph.Task{}, time.Time{}, err
	}
	stamp, err := time.Parse(time.RFC3339Nano, at)
	return latest, stamp, err
}

func (s *Store) CountLandRuns(ctx context.Context, ref graph.TaskRef) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM runs WHERE goal_id=? AND task_id=? AND stage='land'", ref.GoalID, ref.ID).Scan(&count)
	return count, err
}
func (s *Store) PriorLandRun(ctx context.Context, before int64, goal string) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE stage='land' AND goal_id=? AND id<? AND status!='running' ORDER BY id DESC LIMIT 1", goal, before))
}
func (s *Store) SetLandCommits(ctx context.Context, id int64, base, head string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET base_commit=?,candidate_commit=? WHERE id=? AND stage='land' AND status='running'", base, head, id)
	return affected(res, err, "set open land commits")
}

// AllGoalsFinished requires at least one work Goal and derives each Goal's status
// from a single snapshot of its Tasks, including Goals without Tasks.
func (s *Store) AllGoalsFinished(ctx context.Context) (bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.id,t.status,t.blocked_reason
		FROM goals g LEFT JOIN tasks t ON t.goal_id=g.id WHERE g.id NOT IN ('theora-briefer','theora-babysitter') ORDER BY g.id,t.id`)
	if err != nil {
		return false, fmt.Errorf("query release goals: %w", err)
	}
	defer rows.Close()
	goals := make(map[string][]graph.Task)
	for rows.Next() {
		var id string
		var status, reason sql.NullString
		if err := rows.Scan(&id, &status, &reason); err != nil {
			return false, fmt.Errorf("read release goal: %w", err)
		}
		if _, exists := goals[id]; !exists {
			goals[id] = nil
		}
		if status.Valid {
			goals[id] = append(goals[id], graph.Task{Status: graph.Status(status.String), BlockedReason: reason.String})
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("read release goals: %w", err)
	}
	for _, tasks := range goals {
		status := graph.GoalStatus(tasks)
		if status != "done" && status != "closed" {
			return false, nil
		}
	}
	return len(goals) > 0, nil
}

// LatestMergedTask returns the done Task with the largest merge run ID,
// or ErrTaskNotFound when no such Task has a merge run.
func (s *Store) LatestMergedTask(ctx context.Context) (graph.Task, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks
		WHERE (goal_id,id)=(SELECT r.goal_id,r.task_id FROM runs r
		JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
		WHERE t.status='done' AND r.stage='merge' ORDER BY r.id DESC LIMIT 1)`))
}

// LatestReleaseRun includes all outcomes and returns ErrRunNotFound when absent.
func (s *Store) LatestReleaseRun(ctx context.Context) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE stage='release' ORDER BY id DESC LIMIT 1"))
}

// PriorReleaseRun returns the last completed release for this PR before id.
func (s *Store) PriorReleaseRun(ctx context.Context, before int64, pr int) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE stage='release' AND id<? AND status!='running' AND json_valid(result) AND json_extract(result,'$.pr')=? ORDER BY id DESC LIMIT 1", before, pr))
}

// CountReleaseRuns includes unfinished and failed runs, across all attempts.
func (s *Store) CountReleaseRuns(ctx context.Context, ref graph.TaskRef) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM runs WHERE goal_id=? AND task_id=? AND stage='release'", ref.GoalID, ref.ID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count release runs: %w", err)
	}
	return count, nil
}

// GoalIDsWithPrefix uses a literal, case-sensitive prefix and returns IDs in
// lexical order. An empty prefix selects every work Goal; reserved Goals are hidden.
func (s *Store) GoalIDsWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM goals WHERE id NOT IN ('theora-briefer','theora-babysitter') AND substr(id,1,length(?))=? ORDER BY id", prefix, prefix)
	if err != nil {
		return nil, fmt.Errorf("query goal prefix: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read goal prefix: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetReleaseBase records the comparison base computed after the run's fetch.
// The candidate and Task identity remain the snapshot that opened the run.
func (s *Store) SetReleaseBase(ctx context.Context, id int64, base string) error {
	if base == "" {
		return fmt.Errorf("release base is empty")
	}
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET base_commit=? WHERE id=? AND stage='release' AND status='running'", base, id)
	return affected(res, err, "set open release base")
}

// RunningReleaseRuns returns open release runs in ID order, including those
// attached to done Tasks that are not selected by the Task-based reset.
func (s *Store) RunningReleaseRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, "stage IN ('release','land') AND status='running'")
}
