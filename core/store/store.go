// Package store persists graph state and run evidence in SQLite.
package store

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Store struct{ db *sql.DB }

var (
	ErrTaskNotFound       = errors.New("task not found")
	ErrRunNotFound        = errors.New("run not found")
	ErrRunAlreadyFinished = errors.New("run already finished")
)

// Open creates a file-backed store. Connection pragmas also apply if database/sql
// replaces a connection after a driver error.
func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), OmitHost: true}
	q := url.Values{"_pragma": {"journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(5000)"}}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := retryLocked(func() error { _, err := db.Exec(schema); return err }); err != nil {
		return nil, errors.Join(fmt.Errorf("apply schema: %w", err), db.Close())
	}
	if err := addCachedColumn(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := rebuildRuns(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := rebuildEdges(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := ensureDisplayColumns(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := addTaskAllowedColumn(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := addBriefTask(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := addWatchTask(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := addDesignTask(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := fillNullSeq(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := ensureModelUsage(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db}, nil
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

func (s *Store) Close() error { return s.db.Close() }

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
