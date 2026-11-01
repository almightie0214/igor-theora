package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const LanesGoal = "theora-lanes"
const LanesTask = "lanes"

// A reused call ID stays with the lane that produced it.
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
