package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const LanesGoal = "theora-lanes"
const LanesTask = "lanes"

func addLanesTask(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	at := timestamp(time.Now())
	if _, err = tx.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, LanesGoal, "Delegate lanes", "Reserved for lane runs", at); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES(?,?,?,?,'blocked','closed: reserved for lane runs',?,?) ON CONFLICT(goal_id,id) DO NOTHING`, LanesGoal, LanesTask, "Delegate lanes", "Reserved for lane runs", at, at); err != nil {
		return err
	}
	return tx.Commit()
}

func addRunParentColumn(db *sql.DB) error {
	found, err := columnExists(db, "runs", "parent_run")
	if err != nil || found {
		return err
	}
	_, err = db.Exec("ALTER TABLE runs ADD COLUMN parent_run INTEGER")
	if err != nil && !strings.Contains(err.Error(), "duplicate column name: parent_run") {
		return fmt.Errorf("add runs.parent_run: %w", err)
	}
	return nil
}

// RunToolOutput confines reused call IDs to the lane that produced them.
func (s *Store) RunToolOutput(ctx context.Context, runID int64, callID string) (string, error) {
	if callID == "" || regexp.MustCompile(`^gate-[0-9]+-[0-9]+$`).MatchString(callID) {
		return "", fmt.Errorf("unknown lane call_id %q", callID)
	}
	var output string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(payload,'$.output') FROM events WHERE run_id=? AND kind='tool_result' AND json_extract(payload,'$.call_id')=? ORDER BY seq DESC LIMIT 1`, runID, callID).Scan(&output)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("unknown call_id %q", callID)
	}
	if err != nil {
		return "", fmt.Errorf("read lane output: %w", err)
	}
	return output, nil
}

func (s *Store) OpenLaneRuns(ctx context.Context, parentIDs []int64) ([]Run, error) {
	if len(parentIDs) == 0 {
		return nil, nil
	}
	args := make([]any, len(parentIDs))
	for i, id := range parentIDs {
		args[i] = id
	}
	return s.runs(ctx, "status='running' AND parent_run IN ("+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+")", args...)
}

func (s *Store) LaneRuns(ctx context.Context, parentID int64) ([]Run, error) {
	return s.runs(ctx, "parent_run=?", parentID)
}
