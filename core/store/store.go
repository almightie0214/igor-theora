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
var schemaDDL string

var schema = schemaDDL + fmt.Sprintf("\nPRAGMA user_version=%d;", schemaVersion)

const schemaVersion = 5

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
	s, _, err := openStore(path)
	return s, err
}

func openStore(path string) (_ *Store, report MigrateReport, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, report, fmt.Errorf("resolve database path: %w", err)
	}
	if err = os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, report, fmt.Errorf("create database directory: %w", err)
	}
	s, err := openChanges(writerDSN(abs), abs)
	if err != nil {
		return nil, report, fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.Close())
		}
	}()
	ctx := context.Background()
	var version int
	if err = s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return nil, report, fmt.Errorf("read schema version: %w", err)
	}
	report = MigrateReport{FromVersion: version, ToVersion: version}
	empty := false
	if version == 0 {
		if err = s.db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM sqlite_master)").Scan(&empty); err != nil {
			return nil, report, fmt.Errorf("inspect empty database: %w", err)
		}
	}
	if !empty && version != schemaVersion {
		report, err = migrateDatabase(ctx, s.db, abs, version, schemaVersion, migrations, schema)
	} else {
		err = initializeSchema(ctx, s.db)
		if err == nil {
			report.ToVersion = schemaVersion
		}
	}
	if err != nil {
		return nil, report, err
	}
	// Include unqueried tables (0x10000) and bound (0x10) any needed analysis (0x02).
	if _, err = s.db.Exec("PRAGMA optimize=0x10012"); err != nil {
		return nil, report, fmt.Errorf("optimize database: %w", err)
	}
	return s, report, nil
}

func initializeSchema(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema: %w", err)
	}
	defer rollback(tx, &err)
	// A second process may have installed or upgraded the database since inspection.
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != 0 && version != schemaVersion {
		return versionMismatch(version, schemaVersion, "database changed during open; retry")
	}
	if version == 0 {
		var empty bool
		if err = tx.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM sqlite_master)").Scan(&empty); err != nil {
			return err
		}
		if !empty {
			return versionMismatch(version, schemaVersion, "unversioned database is not empty; back up and use an external upgrade procedure")
		}
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	return tx.Commit()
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
