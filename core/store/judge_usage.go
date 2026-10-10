package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// JudgeUsage is one judge invocation (§17.35-3). A zero RunID stores NULL;
// failed invocations are recorded with Error and whatever usage they spent.
type JudgeUsage struct {
	At                                  time.Time
	Purpose, GoalID, TaskID, Model      string
	Error                               string
	RunID                               int64
	Requests, InputTokens, OutputTokens int64
}

type JudgeTotal struct{ Requests, InputTokens, OutputTokens int64 }

// JudgeTotals are UTC day, UTC month and all-time sums.
type JudgeTotals struct{ Today, Month, All JudgeTotal }

func (s *Store) AddJudgeUsage(ctx context.Context, u JudgeUsage) error {
	run := sql.NullInt64{Int64: u.RunID, Valid: u.RunID != 0}
	_, err := s.db.ExecContext(ctx, `INSERT INTO judge_usage(at,purpose,goal_id,task_id,run_id,model,requests,input_tokens,output_tokens,error)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, timestamp(u.At), u.Purpose, u.GoalID, u.TaskID, run, u.Model, u.Requests, u.InputTokens, u.OutputTokens, u.Error)
	if err != nil {
		return fmt.Errorf("add judge usage: %w", err)
	}
	return nil
}

// JudgeTotals sums every row, and the rows in the UTC day and month of now.
func (s *Store) JudgeTotals(ctx context.Context, now time.Time) (JudgeTotals, error) {
	day := now.UTC().Format("2006-01-02")
	var t JudgeTotals
	err := s.db.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(CASE WHEN substr(at,1,10)=?1 THEN requests END),0),COALESCE(SUM(CASE WHEN substr(at,1,10)=?1 THEN input_tokens END),0),COALESCE(SUM(CASE WHEN substr(at,1,10)=?1 THEN output_tokens END),0),
 COALESCE(SUM(CASE WHEN substr(at,1,7)=?2 THEN requests END),0),COALESCE(SUM(CASE WHEN substr(at,1,7)=?2 THEN input_tokens END),0),COALESCE(SUM(CASE WHEN substr(at,1,7)=?2 THEN output_tokens END),0),
 COALESCE(SUM(requests),0),COALESCE(SUM(input_tokens),0),COALESCE(SUM(output_tokens),0) FROM judge_usage`, day, day[:7]).Scan(
		&t.Today.Requests, &t.Today.InputTokens, &t.Today.OutputTokens,
		&t.Month.Requests, &t.Month.InputTokens, &t.Month.OutputTokens,
		&t.All.Requests, &t.All.InputTokens, &t.All.OutputTokens)
	if err != nil {
		return t, fmt.Errorf("sum judge usage: %w", err)
	}
	return t, nil
}

// JudgeUsageBy sums rows per Goal when goal is empty, otherwise per Task of that Goal.
func (s *Store) JudgeUsageBy(ctx context.Context, goal string) (map[string]JudgeTotal, error) {
	query := `SELECT goal_id,SUM(requests),SUM(input_tokens),SUM(output_tokens) FROM judge_usage GROUP BY goal_id`
	var args []any
	if goal != "" {
		query = `SELECT task_id,SUM(requests),SUM(input_tokens),SUM(output_tokens) FROM judge_usage WHERE goal_id=? GROUP BY task_id`
		args = append(args, goal)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query judge usage: %w", err)
	}
	defer rows.Close()
	totals := map[string]JudgeTotal{}
	for rows.Next() {
		var id string
		var t JudgeTotal
		if err := rows.Scan(&id, &t.Requests, &t.InputTokens, &t.OutputTokens); err != nil {
			return nil, fmt.Errorf("read judge usage: %w", err)
		}
		totals[id] = t
	}
	return totals, rows.Err()
}
