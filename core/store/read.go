package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

// Does not apply schema. The caller owns the connection.
func OpenReadOnly(path string) (*Store, error) {
	return openReadOnly(path)
}

func ReadExecutionControl(ctx context.Context, path string) (ExecutionControl, error) {
	s, err := OpenReadOnly(path)
	if err != nil {
		return ExecutionControl{}, err
	}
	control, err := s.ExecutionControl(ctx)
	return control, errors.Join(err, s.Close())
}

// Read-only mode and query_only also apply to replacement connections.
// Immutable mode is not used: SQLite may create WAL/SHM sidecars, and commits from other connections must stay visible.
func openReadOnly(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve read database path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("inspect read database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("read database is not a regular file")
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), OmitHost: true}
	u.RawQuery = url.Values{"mode": {"ro"}, "_pragma": {"query_only(ON)", "foreign_keys(ON)", "busy_timeout(5000)"}}.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open read database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return nil, errors.Join(fmt.Errorf("read schema version: %w", err), db.Close())
	}
	if version != schemaVersion {
		advice := "run theora db migrate (or theora run) to upgrade safely"
		if version > schemaVersion {
			advice = "a newer Theora binary is required"
		}
		return nil, errors.Join(versionMismatch(version, schemaVersion, advice), db.Close())
	}

	return &Store{db: db}, nil
}
