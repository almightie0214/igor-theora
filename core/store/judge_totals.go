package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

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

func (s *Store) JudgeMonthUSD(ctx context.Context, now time.Time) (float64, error) {
	var total float64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(estimated_usd),0) FROM usage WHERE kind='judge' AND at>=?`, now.UTC().Format("2006-01")+"-01T00:00:00Z").Scan(&total); err != nil {
		return 0, fmt.Errorf("sum judge month cost: %w", err)
	}
	return total, nil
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
