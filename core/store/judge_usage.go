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

// One judge call is one usage row, so Requests counts calls and TypeSafe follows the provider column.
type JudgeTotal struct {
	Requests, InputTokens, OutputTokens int64
	TypeSafeInputTokens, TypeSafeRows   int64
}

type JudgeTotals struct{ Today, Month, All JudgeTotal }

func (t *JudgeTotal) add(u JudgeTotal) {
	t.Requests += u.Requests
	t.InputTokens += u.InputTokens
	t.OutputTokens += u.OutputTokens
	t.TypeSafeInputTokens += u.TypeSafeInputTokens
	t.TypeSafeRows += u.TypeSafeRows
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
	rows, err := s.db.QueryContext(ctx, `SELECT substr(at,1,10),`+judgeTotalColumns+` FROM usage WHERE kind='judge' GROUP BY substr(at,1,10),provider`)
	if err != nil {
		return totals, fmt.Errorf("sum judge usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var at string
		var u JudgeTotal
		if err := scanJudgeTotal(rows, &at, &u); err != nil {
			return totals, err
		}
		totals.All.add(u)
		if at == day {
			totals.Today.add(u)
		}
		if strings.HasPrefix(at, day[:7]) {
			totals.Month.add(u)
		}
	}
	return totals, rows.Err()
}

const judgeTotalColumns = `COUNT(*),COALESCE(SUM(input),0),COALESCE(SUM(output),0),
 COALESCE(SUM(CASE WHEN provider='typesafe' THEN input END),0),COUNT(CASE WHEN provider='typesafe' THEN 1 END)`

func (s *Store) JudgeUsageBy(ctx context.Context, goal string) (map[string]JudgeTotal, error) {
	query := `SELECT goal_id,` + judgeTotalColumns + ` FROM usage WHERE kind='judge' GROUP BY goal_id,provider`
	var args []any
	if goal != "" {
		query = `SELECT task_id,` + judgeTotalColumns + ` FROM usage WHERE kind='judge' AND goal_id=? GROUP BY task_id,provider`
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
		var u JudgeTotal
		if err := scanJudgeTotal(rows, &id, &u); err != nil {
			return nil, err
		}
		t := totals[id]
		t.add(u)
		totals[id] = t
	}
	return totals, rows.Err()
}

func scanJudgeTotal(rows *sql.Rows, id *string, u *JudgeTotal) error {
	if err := rows.Scan(id, &u.Requests, &u.InputTokens, &u.OutputTokens, &u.TypeSafeInputTokens, &u.TypeSafeRows); err != nil {
		return fmt.Errorf("read judge usage: %w", err)
	}
	return nil
}
