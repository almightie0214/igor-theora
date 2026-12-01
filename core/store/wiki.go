package store

import (
	"context"
	"fmt"
)

const WikiGoal = "-5"
const WikiTask = "-5"

func (s *Store) StartWikiRun(ctx context.Context, run Run) (int64, error) {
	run.GoalID, run.TaskID, run.Stage = WikiGoal, WikiTask, "wiki"
	return s.startSideRun(ctx, run)
}

func (s *Store) startSideRun(ctx context.Context, run Run) (id int64, err error) {
	if err := checkSideRunStart(run); err != nil {
		return 0, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at,worktree,base_commit,candidate_commit,merged_commit,parent_run)
 VALUES(?,?,?,?,?,'running',?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,0))`, run.GoalID, run.TaskID, run.Attempt, run.Round, run.Stage, timestamp(run.StartedAt), run.Worktree, run.BaseCommit, run.CandidateCommit, run.MergedCommit, run.ParentRun)
	if err != nil {
		return 0, fmt.Errorf("start %s run: %w", run.Stage, err)
	}
	id, err = result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read %s run id: %w", run.Stage, err)
	}
	return id, nil
}

func checkSideRunStart(run Run) error {
	if run.ID != 0 || run.Failure != "" || !run.FinishedAt.IsZero() || run.Result != "" || run.Progress != "" || run.Model != "" {
		return fmt.Errorf("start %s run requires empty output fields", run.Stage)
	}
	if (run.Status != "" && run.Status != "running") || run.StartedAt.IsZero() {
		return fmt.Errorf("start %s run requires running status and a nonzero start time", run.Stage)
	}
	return checkRunStage(run)
}

func (s *Store) RequestWiki(ctx context.Context, goal string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE goals
 SET wiki_request=(SELECT COALESCE(MAX(wiki_request),0)+1 FROM goals)
 WHERE id=? AND wiki_request=0`, goal)
	if err != nil {
		return fmt.Errorf("request wiki: %w", err)
	}
	return nil
}

func (s *Store) ConsumeWiki(ctx context.Context, goals []string) error {
	return s.updateWiki(ctx, goals, "wiki_request=0,wiki_failures=0")
}

func (s *Store) FailWiki(ctx context.Context, goals []string) error {
	return s.updateWiki(ctx, goals, "wiki_failures=wiki_failures+1")
}

func (s *Store) updateWiki(ctx context.Context, goals []string, set string) error {
	if len(goals) == 0 {
		return nil
	}
	args := make([]any, len(goals))
	for i, goal := range goals {
		args[i] = goal
	}
	_, err := s.db.ExecContext(ctx, `UPDATE goals SET `+set+` WHERE id IN (`+placeholders(len(goals))+`)`, args...)
	if err != nil {
		return fmt.Errorf("update wiki state: %w", err)
	}
	return nil
}

// Only reachable Git trailers establish publication; successful runs remain pending.
func (s *Store) PendingWiki(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.id FROM goals g
 WHERE g.wiki_request>0 AND g.wiki_failures<2
 AND EXISTS(SELECT 1 FROM tasks WHERE goal_id=g.id)
 AND NOT EXISTS(SELECT 1 FROM tasks WHERE goal_id=g.id AND status<>'done')
 ORDER BY g.wiki_request`)
	if err != nil {
		return nil, fmt.Errorf("query pending wiki: %w", err)
	}
	defer rows.Close()
	var goals []string
	for rows.Next() {
		var goal string
		if err := rows.Scan(&goal); err != nil {
			return nil, fmt.Errorf("read pending wiki: %w", err)
		}
		goals = append(goals, goal)
	}
	return goals, rows.Err()
}
