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

// Read only the audit schema so older project and home databases need no writer Open.
func ReadJudgeAudit(ctx context.Context, path string) (audit []JudgeAudit, err error) {
	s, err := openReadOnly(path, []string{"SELECT id," + judgeUsageColumns + " FROM judge_usage LIMIT 0"})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('judge_usage') WHERE name IN ('spend_key','spend_at','estimated_usd')`).Scan(&count); err != nil {
		return nil, err
	}
	metadata := "NULL,NULL,NULL"
	switch count {
	case 0:
	case 3:
		metadata = "spend_key,spend_at,estimated_usd"
	default:
		return nil, fmt.Errorf("incomplete judge spend columns")
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,"+judgeUsageColumns+","+metadata+" FROM judge_usage ORDER BY id")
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

func addJudgeSpendColumns(ctx context.Context, tx *sql.Tx) error {
	for _, column := range []struct{ name, kind string }{{"spend_key", "TEXT"}, {"spend_at", "TEXT"}, {"estimated_usd", "REAL"}} {
		var found bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('judge_usage') WHERE name=?)", column.name).Scan(&found); err != nil {
			return err
		}
		if !found {
			if _, err := tx.ExecContext(ctx, "ALTER TABLE judge_usage ADD COLUMN "+column.name+" "+column.kind); err != nil {
				return err
			}
		}
	}
	return nil
}

func installJudgeSpendChecks(ctx context.Context, tx *sql.Tx) error {
	for _, event := range []string{"INSERT", "UPDATE"} {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER IF NOT EXISTS judge_spend_`+strings.ToLower(event)+` BEFORE `+event+` ON judge_usage
 WHEN NOT ((NEW.spend_key IS NULL AND NEW.spend_at IS NULL AND NEW.estimated_usd IS NULL)
 OR (NEW.spend_key IS NOT NULL AND NEW.spend_at IS NOT NULL AND NEW.estimated_usd IS NOT NULL
 AND length(trim(NEW.spend_key))>0 AND length(NEW.spend_at)>0
 AND NEW.estimated_usd>=0 AND NEW.estimated_usd<=1.7976931348623157e308))
 BEGIN SELECT RAISE(ABORT,'invalid judge spend metadata'); END`)
		if err != nil {
			return err
		}
	}
	return nil
}
