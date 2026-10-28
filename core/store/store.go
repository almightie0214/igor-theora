package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

type Store struct {
	db      *sql.DB
	changes *changes
}

var (
	ErrTaskNotFound       = errors.New("task not found")
	ErrRunNotFound        = errors.New("run not found")
	ErrRunAlreadyFinished = errors.New("run already finished")
)

// Connection pragmas also apply if database/sql replaces a connection after a driver error.
func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	s, err := openChanges(writerDSN(abs), abs)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db := s.db
	if err := retryLocked(func() (err error) {
		ctx := context.Background()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer rollback(tx, &err)
		var oldView bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='view' AND name='chat_marks' AND instr(sql,?)=0)`, "kind IN ('newchat','delivery')").Scan(&oldView); err != nil {
			return err
		}
		if oldView {
			if _, err = tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS chat_marks_insert; DROP VIEW chat_marks`); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, schema); err != nil {
			return err
		}
		if err = ensureTaskInputs(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	}); err != nil {
		return nil, errors.Join(fmt.Errorf("apply schema: %w", err), s.Close())
	}
	for _, change := range []func(*sql.DB) error{
		addCachedColumn,
		func(db *sql.DB) error { return addRunModelColumn(db, fillRunModelColumn) },
		rebuildRuns, rebuildEdges, rebuildJudgeUsage,
		ensureDisplayColumns, addTaskAllowedColumn, addTaskMetadataColumns, addGoalStoppedColumn, ensureExecutionSchema, addBriefTask,
		addAssistantKind, addDesignTask, addRetroTask, addLanesTask, fillNullSeq, ensureModelUsage,
		addRunCacheColumn, ensureCacheTrigger,
	} {
		if err := change(db); err != nil {
			return nil, errors.Join(err, s.Close())
		}
	}
	if err := retryLocked(func() error { _, err := db.Exec("ANALYZE"); return err }); err != nil {
		return nil, errors.Join(fmt.Errorf("analyze database: %w", err), s.Close())
	}
	return s, nil
}

func writerDSN(path string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	u.RawQuery = url.Values{
		"_pragma": {"journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(5000)"},
		"_txlock": {"immediate"},
	}.Encode()
	return u.String()
}

func addCachedColumn(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(runs)")
	if err != nil {
		return fmt.Errorf("inspect runs columns: %w", err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return errors.Join(fmt.Errorf("read runs column: %w", err), rows.Close())
		}
		found = found || name == "cached_input_tokens"
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("inspect runs columns: %w", err)
	}
	if !found {
		if _, err := db.Exec("ALTER TABLE runs ADD COLUMN cached_input_tokens INTEGER NOT NULL DEFAULT 0"); err != nil {
			// Another opener may have added the column after our inspection.
			if !strings.Contains(err.Error(), "duplicate column name: cached_input_tokens") {
				return fmt.Errorf("add cached input column: %w", err)
			}
		}
	}
	return nil
}

// The column and the fill of terminal rows commit together. The body is a parameter so tests can fail the fill after ALTER TABLE.
func addRunModelColumn(db *sql.DB, body func(context.Context, *sql.Conn) error) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("run model connection: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	err = func() (err error) {
		if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			return fmt.Errorf("lock run model fill: %w", err)
		}
		defer func() {
			if err != nil {
				_, failure := conn.ExecContext(ctx, "ROLLBACK")
				if failure == nil && strings.Contains(err.Error(), "duplicate column name: model") {
					err = nil // Another opener already committed the column and fill.
				} else {
					err = errors.Join(err, failure)
				}
			}
		}()
		if err := body(ctx, conn); err != nil {
			return fmt.Errorf("fill run model column: %w", err)
		}
		if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
			return fmt.Errorf("commit run model fill: %w", err)
		}
		return nil
	}()
	if err != nil {
		return err
	}
	// An engine child can still finish a row without model after the column exists; fill only recent empty terminal rows on every open.
	_, err = conn.ExecContext(ctx, `UPDATE runs SET model=`+runModelSQL+`
	 WHERE model='' AND status<>'running'
	 AND finished_at >= strftime('%Y-%m-%dT%H:%M:%SZ','now','-7 days')`)
	if err != nil {
		return fmt.Errorf("supplement recent run models: %w", err)
	}
	return nil
}

func fillRunModelColumn(ctx context.Context, conn *sql.Conn) error {
	var found bool
	if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('runs') WHERE name='model')").Scan(&found); err != nil {
		return fmt.Errorf("inspect run model column: %w", err)
	}
	if found {
		return nil
	}
	if _, err := conn.ExecContext(ctx, "ALTER TABLE runs ADD COLUMN model TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("add run model column: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE runs SET model="+runModelSQL+" WHERE status<>'running'"); err != nil {
		return fmt.Errorf("fill terminal run models: %w", err)
	}
	return nil
}

func addTaskAllowedColumn(db *sql.DB) error {
	found, err := columnExists(db, "tasks", "allowed")
	if err != nil || found {
		return err
	}
	_, err = db.Exec("ALTER TABLE tasks ADD COLUMN allowed TEXT NOT NULL DEFAULT '[]'")
	if err != nil && !strings.Contains(err.Error(), "duplicate column name: allowed") {
		return fmt.Errorf("add tasks.allowed: %w", err)
	}
	return nil
}

func addTaskMetadataColumns(db *sql.DB) error {
	for _, name := range []string{"compare", "reverts"} {
		found, err := columnExists(db, "tasks", name)
		if err != nil {
			return err
		}
		if found {
			continue
		}
		_, err = db.Exec("ALTER TABLE tasks ADD COLUMN " + name + " TEXT NOT NULL DEFAULT ''")
		if err != nil && !strings.Contains(err.Error(), "duplicate column name: "+name) {
			return fmt.Errorf("add tasks.%s: %w", name, err)
		}
	}
	return nil
}

func (s *Store) Close() error {
	if s.changes != nil {
		return s.changes.close(s.db)
	}
	return s.db.Close()
}

func timestamp(at time.Time) string { return at.UTC().Format(time.RFC3339) }

func rollback(tx *sql.Tx, err *error) {
	if failure := tx.Rollback(); failure != nil && !errors.Is(failure, sql.ErrTxDone) {
		*err = errors.Join(*err, fmt.Errorf("roll back transaction: %w", failure))
	}
}

func affected(result sql.Result, err error, operation string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s row count: %w", operation, err)
	}
	if n != 1 {
		return fmt.Errorf("%s: expected one affected row, got %d", operation, n)
	}
	return nil
}
