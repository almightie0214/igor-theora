package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const judgeUsageColumns = "at,purpose,goal_id,task_id,run_id,model,requests,input_tokens,output_tokens,error"

type JudgeSpend struct {
	Key          string
	At           time.Time
	EstimatedUSD float64
}

type JudgeAudit struct {
	ID int64
	JudgeUsage
}

func checkJudgeSpend(spend *JudgeSpend) error {
	if spend == nil {
		return nil
	}
	if strings.TrimSpace(spend.Key) == "" || spend.At.IsZero() {
		return fmt.Errorf("judge spend requires key and posting time")
	}
	if spend.EstimatedUSD < 0 || math.IsNaN(spend.EstimatedUSD) || math.IsInf(spend.EstimatedUSD, 0) {
		return fmt.Errorf("judge spend requires finite nonnegative estimated USD")
	}
	return nil
}

// ReadJudgeAudit reads audit rows without opening a writer connection.
func ReadJudgeAudit(ctx context.Context, path string) (audit []JudgeAudit, err error) {
	s, err := OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, "SELECT id,"+judgeUsageColumns+",spend_key,spend_at,estimated_usd FROM judge_usage ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("query judge audit: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		u, err := scanJudgeAudit(rows)
		if err != nil {
			return nil, fmt.Errorf("read judge audit %d: %w", u.ID, err)
		}
		audit = append(audit, u)
	}
	return audit, rows.Err()
}

func scanJudgeAudit(rows *sql.Rows) (u JudgeAudit, err error) {
	var at string
	var run sql.NullInt64
	var key, spendAt sql.NullString
	var usd sql.NullFloat64
	err = rows.Scan(&u.ID, &at, &u.Purpose, &u.GoalID, &u.TaskID, &run, &u.Model, &u.Requests, &u.InputTokens, &u.OutputTokens, &u.Error, &key, &spendAt, &usd)
	if err != nil {
		return u, err
	}
	u.RunID = run.Int64
	if u.At, err = time.Parse(time.RFC3339, at); err != nil {
		return u, err
	}
	if !key.Valid && !spendAt.Valid && !usd.Valid {
		return u, nil
	}
	if !key.Valid || !spendAt.Valid || !usd.Valid {
		return u, fmt.Errorf("incomplete judge spend metadata")
	}
	posted, err := time.Parse(time.RFC3339, spendAt.String)
	if err != nil {
		return u, err
	}
	u.Spend = &JudgeSpend{Key: key.String, At: posted, EstimatedUSD: usd.Float64}
	return u, checkJudgeSpend(u.Spend)
}
