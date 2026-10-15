package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

var ErrReadSchemaUnsupported = errors.New("database schema does not support project reads")

// OpenReadOnly opens an existing database without applying schema or migrations.
// The caller owns the connection and must close it. SQLite's read-only mode and
// per-connection query_only pragma also apply to replacement connections.
// SQLite may create WAL/SHM sidecars to read a WAL database; immutable mode is
// deliberately not used so commits from other connections remain visible.
func OpenReadOnly(path string) (*Store, error) {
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
	if err := checkReadSchema(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db}, nil
}

// Check the columns used by project board, task detail and log reads. Extra
// columns and newer CHECK values are harmless; missing read columns are not.
func checkReadSchema(db *sql.DB) error {
	for _, query := range []string{
		"SELECT " + goalColumns + ",created_at FROM goals LIMIT 0",
		"SELECT " + taskColumns + ",created_at,updated_at FROM tasks LIMIT 0",
		"SELECT goal_id,from_goal,from_task,to_task FROM task_edges LIMIT 0",
		"SELECT " + runColumns + " FROM runs LIMIT 0",
		"SELECT seq,run_id,at,kind,payload FROM events LIMIT 0",
	} {
		rows, err := db.Query(query)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrReadSchemaUnsupported, err)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return fmt.Errorf("inspect read schema: %w", err)
		}
	}
	return nil
}
