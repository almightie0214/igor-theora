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
	"time"
)

//go:embed schema.sql
var schema string

const schemaVersion = 1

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
func Open(path string) (_ *Store, err error) {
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
	defer func() {
		if err != nil {
			err = errors.Join(err, s.Close())
		}
	}()
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin schema: %w", err)
	}
	defer rollback(tx, &err)
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return nil, fmt.Errorf("read schema version: %w", err)
	}
	valid := version == schemaVersion
	if version == 0 {
		var tables bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table')").Scan(&tables); err != nil {
			return nil, fmt.Errorf("inspect empty database: %w", err)
		}
		valid = !tables
	}
	if !valid {
		return nil, fmt.Errorf("DB 초기화 필요: user_version=%d (expected %d)", version, schemaVersion)
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err = ensureAttemptMode(ctx, tx); err != nil {
		return nil, err
	}
	if err = ensureTaskInputs(ctx, tx); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit schema: %w", err)
	}
	// Include unqueried tables (0x10000) and bound (0x10) any needed analysis (0x02).
	if _, err = s.db.Exec("PRAGMA optimize=0x10012"); err != nil {
		return nil, fmt.Errorf("optimize database: %w", err)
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
