package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const runsNextSQL = `CREATE TABLE runs_next (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','maestro','release','brief','watch','land','curate','goal_review','design','retro','design_review','check','wiki','grade','advisor')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  result TEXT,
  progress TEXT,
  model TEXT NOT NULL DEFAULT '',
  cache TEXT,
  parent_run INTEGER,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id))`

// Foreign-key pragmas and the transaction must share one connection.
func rebuildRuns(db *sql.DB) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect for runs rebuild: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	present, err := runsHaveStages(ctx, conn)
	if err != nil || present {
		return err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return fmt.Errorf("disable foreign keys for runs rebuild: %w", err)
	}
	defer func() {
		_, failure := conn.ExecContext(ctx, "PRAGMA foreign_keys=ON")
		err = errors.Join(err, failure)
	}()
	if err := rebuildRunsTable(ctx, conn); err != nil {
		// A concurrent opener may have completed the change after our inspection.
		present, readErr := runsHaveStages(ctx, conn)
		if readErr == nil && present {
			return nil
		}
		return errors.Join(fmt.Errorf("rebuild runs: %w", err), readErr)
	}
	return nil
}

func runsHaveStages(ctx context.Context, q rowReader) (bool, error) {
	var definition string
	if err := q.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type='table' AND name='runs'").Scan(&definition); err != nil {
		return false, fmt.Errorf("inspect runs definition: %w", err)
	}
	present := stageValues(definition)
	for _, stage := range stageValues(schema) {
		found := false
		for _, value := range present {
			found = found || value == stage
		}
		if !found {
			return false, nil
		}
	}
	return true, nil
}

// Only the stage IN list, not literals elsewhere in the table definition.
func stageValues(definition string) []string {
	match := regexp.MustCompile(`(?is)\bstage\s+IN\s*\(([^)]*)\)`).FindStringSubmatch(definition)
	if match == nil {
		return nil
	}
	values := strings.Split(match[1], ",")
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	return values
}

func rebuildRunsTable(ctx context.Context, conn *sql.Conn) (err error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	// This first write serializes openers before reading the definition again.
	if _, err := tx.ExecContext(ctx, runsNextSQL); err != nil {
		return err
	}
	present, err := runsHaveStages(ctx, tx)
	if err != nil || present {
		return err // Rollback also removes runs_next if another opener finished.
	}
	columns, err := runsSourceColumns(ctx, tx)
	if err != nil {
		return err
	}
	drops, objects, err := tableObjectsSQL(ctx, tx, "runs")
	if err != nil {
		return err
	}
	var sequence int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name='runs'").Scan(&sequence); err != nil {
		return err
	}
	statements := append(drops,
		"INSERT INTO runs_next ("+columns+") SELECT * FROM runs",
		"DROP TABLE runs",
		"ALTER TABLE runs_next RENAME TO runs",
	)
	for _, statement := range append(statements, objects...) {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sqlite_sequence SET seq=MAX(seq,?) WHERE name='runs'", sequence); err != nil {
		return err
	}
	return tx.Commit()
}

// Column order differs when cached_input_tokens was added after the original table.
func runsSourceColumns(ctx context.Context, tx *sql.Tx) (string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM pragma_table_info('runs') ORDER BY cid")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", err
		}
		columns = append(columns, `"`+strings.ReplaceAll(name, `"`, `""`)+`"`)
	}
	return strings.Join(columns, ","), rows.Err()
}

// SQLite validates every trigger and view on rename, including references from other tables.
// Keep their original SQL instead of guessing dependencies from SQL text.
func tableObjectsSQL(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, table string) (drops, objects []string, err error) {
	rows, err := q.QueryContext(ctx, `SELECT type,name,sql FROM sqlite_master
	 WHERE sql IS NOT NULL AND ((type='index' AND tbl_name=?) OR type IN ('trigger','view'))
	 ORDER BY CASE type WHEN 'view' THEN 0 WHEN 'trigger' THEN 1 ELSE 2 END,rowid`, table)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, name, statement string
		if err := rows.Scan(&kind, &name, &statement); err != nil {
			return nil, nil, err
		}
		if kind != "index" {
			drops = append([]string{"DROP " + kind + ` "` + strings.ReplaceAll(name, `"`, `""`) + `"`}, drops...)
		}
		objects = append(objects, statement)
	}
	return drops, objects, rows.Err()
}
