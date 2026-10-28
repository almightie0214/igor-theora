package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Audit additions and purpose expansion share a writer lock and rollback boundary.
func rebuildJudgeUsage(db *sql.DB) (err error) {
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("lock judge usage schema: %w", err)
	}
	defer rollback(tx, &err)
	if err := addJudgeSpendColumns(ctx, tx); err != nil {
		return fmt.Errorf("add judge spend columns: %w", err)
	}
	present, err := judgeUsageHasMemory(ctx, tx)
	if err != nil {
		return err
	}
	if !present {
		if err := rebuildJudgeUsageTable(ctx, tx); err != nil {
			return fmt.Errorf("rebuild judge usage: %w", err)
		}
	}
	if err := installJudgeSpendChecks(ctx, tx); err != nil {
		return fmt.Errorf("install judge spend checks: %w", err)
	}
	return tx.Commit()
}

func judgeUsageHasMemory(ctx context.Context, q rowReader) (bool, error) {
	var definition string
	err := q.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE name='judge_usage' AND type='table'").Scan(&definition)
	return strings.Contains(definition, "'memory'"), err
}

func rebuildJudgeUsageTable(ctx context.Context, tx *sql.Tx) error {
	_, definition, _ := strings.Cut(schema, "CREATE TABLE IF NOT EXISTS judge_usage (")
	definition, _, _ = strings.Cut(definition, ";")
	if _, err := tx.ExecContext(ctx, "CREATE TABLE judge_usage_next ("+definition); err != nil {
		return err
	}
	var sequence int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name='judge_usage'").Scan(&sequence); err != nil {
		return err
	}
	columns := "id," + judgeUsageColumns + ",spend_key,spend_at,estimated_usd"
	for _, statement := range []string{
		"INSERT INTO judge_usage_next (" + columns + ") SELECT " + columns + " FROM judge_usage",
		"DROP TABLE judge_usage",
		"ALTER TABLE judge_usage_next RENAME TO judge_usage",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE sqlite_sequence SET seq=MAX(seq,?) WHERE name='judge_usage'", sequence)
	return err
}
