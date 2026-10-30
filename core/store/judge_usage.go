package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// A failed invocation still records the tokens it spent (§12.9).
type JudgeUsage struct {
	At                                  time.Time
	Purpose, GoalID, TaskID, Model      string
	Error                               string
	RunID                               int64
	Requests, InputTokens, OutputTokens int64
	Spend                               *JudgeSpend
}

type JudgeTotal struct {
	Requests, InputTokens, OutputTokens int64
	TypeSafeInputTokens, TypeSafeRows   int64
}

type JudgeTotals struct{ Today, Month, All JudgeTotal }

// Rows predating source prefixes were all TypeSafe requests.
func IsTypeSafeJudgeModel(model string) bool {
	return !strings.Contains(model, ":") || strings.HasPrefix(model, "typesafe:")
}

func (t *JudgeTotal) add(model string, count int64, u JudgeTotal) {
	t.Requests += u.Requests
	t.InputTokens += u.InputTokens
	t.OutputTokens += u.OutputTokens
	if IsTypeSafeJudgeModel(model) {
		t.TypeSafeInputTokens += u.InputTokens
		t.TypeSafeRows += count
	}
}

func (s *Store) AddJudgeUsage(ctx context.Context, u JudgeUsage) error {
	if err := checkJudgeSpend(u.Spend); err != nil {
		return err
	}
	run := sql.NullInt64{Int64: u.RunID, Valid: u.RunID != 0}
	columns, values := judgeUsageColumns, "?,?,?,?,?,?,?,?,?,?"
	args := []any{timestamp(u.At), u.Purpose, u.GoalID, u.TaskID, run, u.Model, u.Requests, u.InputTokens, u.OutputTokens, u.Error}
	if u.Spend != nil {
		columns += ",spend_key,spend_at,estimated_usd"
		values += ",?,?,?"
		args = append(args, u.Spend.Key, u.Spend.At.UTC().Format(time.RFC3339Nano), u.Spend.EstimatedUSD)
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO judge_usage("+columns+") VALUES("+values+")", args...)
	if err != nil {
		return fmt.Errorf("add judge usage: %w", err)
	}
	return nil
}

func (s *Store) JudgeTotals(ctx context.Context, now time.Time) (JudgeTotals, error) {
	day := now.UTC().Format("2006-01-02")
	var totals JudgeTotals
	rows, err := s.db.QueryContext(ctx, `SELECT substr(at,1,10),model,COUNT(*),SUM(requests),SUM(input_tokens),SUM(output_tokens) FROM judge_usage GROUP BY substr(at,1,10),model`)
	if err != nil {
		return totals, fmt.Errorf("sum judge usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var at, model string
		var count int64
		var u JudgeTotal
		if err := rows.Scan(&at, &model, &count, &u.Requests, &u.InputTokens, &u.OutputTokens); err != nil {
			return totals, fmt.Errorf("read judge totals: %w", err)
		}
		totals.All.add(model, count, u)
		if at == day {
			totals.Today.add(model, count, u)
		}
		if strings.HasPrefix(at, day[:7]) {
			totals.Month.add(model, count, u)
		}
	}
	return totals, rows.Err()
}

func (s *Store) JudgeUsageBy(ctx context.Context, goal string) (map[string]JudgeTotal, error) {
	query := `SELECT goal_id,model,COUNT(*),SUM(requests),SUM(input_tokens),SUM(output_tokens) FROM judge_usage GROUP BY goal_id,model`
	var args []any
	if goal != "" {
		query = `SELECT task_id,model,COUNT(*),SUM(requests),SUM(input_tokens),SUM(output_tokens) FROM judge_usage WHERE goal_id=? GROUP BY task_id,model`
		args = append(args, goal)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query judge usage: %w", err)
	}
	defer rows.Close()
	totals := map[string]JudgeTotal{}
	for rows.Next() {
		var id, model string
		var count int64
		var u JudgeTotal
		if err := rows.Scan(&id, &model, &count, &u.Requests, &u.InputTokens, &u.OutputTokens); err != nil {
			return nil, fmt.Errorf("read judge usage: %w", err)
		}
		t := totals[id]
		t.add(model, count, u)
		totals[id] = t
	}
	return totals, rows.Err()
}
