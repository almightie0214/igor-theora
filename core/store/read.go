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

var ErrReadSchemaUnsupported = errors.New("database schema does not support project reads")

// Does not apply schema. The caller owns the connection.
func OpenReadOnly(path string) (*Store, error) {
	return openReadOnly(path, readSchema)
}

// Execution reads do not require the additional board columns.
func ReadExecutionControl(ctx context.Context, path string) (ExecutionControl, error) {
	s, err := openReadOnly(path, []string{"SELECT 1 FROM goals, tasks, run_control LIMIT 0"})
	if err != nil {
		return ExecutionControl{}, err
	}
	control, err := s.ExecutionControl(ctx)
	return control, errors.Join(err, s.Close())
}

// Read-only mode and query_only also apply to replacement connections.
// Immutable mode is not used: SQLite may create WAL/SHM sidecars, and commits from other connections must stay visible.
func openReadOnly(path string, schema []string) (*Store, error) {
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
	if err := checkReadSchema(db, schema); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	found, err := columnExists(db, "tasks", "pause_reason")
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db, pauseReasonAbsent: !found}, nil
}

// Extra columns and newer CHECK values are harmless; missing read columns are not.
var readSchema = []string{
	"SELECT " + goalColumns + ",created_at FROM goals LIMIT 0",
	"SELECT " + taskBaseColumns + ",created_at,updated_at FROM tasks LIMIT 0",
	"SELECT goal_id,from_goal,from_task,to_task FROM task_edges LIMIT 0",
	"SELECT " + runColumns + " FROM runs LIMIT 0",
	"SELECT seq,run_id,at,kind,payload FROM events LIMIT 0",
	"SELECT " + designChatColumns + " FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id LIMIT 0",
	"SELECT " + designTurnColumns + " FROM design_turns t LEFT JOIN runs r ON r.id=t.run_id LIMIT 0",
}

func checkReadSchema(db *sql.DB, schema []string) error {
	for _, query := range schema {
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
