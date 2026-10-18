package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Expand the purpose CHECK without losing usage or the next generated id.
func rebuildJudgeUsage(db *sql.DB) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect for judge usage rebuild: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	present, err := judgeUsageHasLessons(ctx, conn)
	if err != nil || present {
		return err
	}
	if err := rebuildJudgeUsageTable(ctx, conn); err != nil {
		present, readErr := judgeUsageHasLessons(ctx, conn)
		if readErr == nil && present {
			return nil
		}
		return errors.Join(fmt.Errorf("rebuild judge usage: %w", err), readErr)
	}
	return nil
}

func judgeUsageHasLessons(ctx context.Context, q rowReader) (bool, error) {
	var definition string
	err := q.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE name='judge_usage' AND type='table'").Scan(&definition)
	return strings.Contains(definition, "'assistant_detect'"), err
}

func rebuildJudgeUsageTable(ctx context.Context, conn *sql.Conn) (err error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	_, definition, _ := strings.Cut(schema, "CREATE TABLE IF NOT EXISTS judge_usage (")
	definition, _, _ = strings.Cut(definition, ";")
	// The first write serializes concurrent openers before checking again.
	if _, err := tx.ExecContext(ctx, "CREATE TABLE judge_usage_next ("+definition); err != nil {
		return err
	}
	present, err := judgeUsageHasLessons(ctx, tx)
	if err != nil || present {
		return err
	}
	var sequence int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name='judge_usage'").Scan(&sequence); err != nil {
		return err
	}
	for _, statement := range []string{
		"INSERT INTO judge_usage_next SELECT * FROM judge_usage",
		"DROP TABLE judge_usage",
		"ALTER TABLE judge_usage_next RENAME TO judge_usage",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sqlite_sequence SET seq=MAX(seq,?) WHERE name='judge_usage'", sequence); err != nil {
		return err
	}
	return tx.Commit()
}
