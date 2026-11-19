package store

import (
	"context"
	"fmt"
)

// RunCommandRecord resolves an engine-issued execution ID, never a provider ID
// or a native CLI tool result.
func (s *Store) RunCommandRecord(ctx context.Context, runID int64, callID string) (seq int64, payload string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT e.seq,e.payload FROM events e
 WHERE e.run_id=? AND e.kind='tool_result' AND json_extract(e.payload,'$.run_check.call_id')=?
 AND json_type(e.payload,'$.run_check')='object'
 AND json_extract(e.payload,'$.type')='function_call_output'
 AND EXISTS(SELECT 1 FROM events c WHERE c.run_id=e.run_id AND c.kind='tool_call'
 AND c.seq<e.seq AND json_extract(c.payload,'$.call_id')=json_extract(e.payload,'$.call_id') AND json_extract(c.payload,'$.name')='run'
 AND json_extract(c.payload,'$.type')='function_call')
 ORDER BY e.seq LIMIT 1`, runID, callID).Scan(&seq, &payload)
	if err != nil {
		err = fmt.Errorf("read run execution %d/%s: %w", runID, callID, err)
	}
	return
}

// WriterRuns lists only runs allowed to write this parent's shared worktree.
func (s *Store) WriterRuns(ctx context.Context, parent, self int64) ([]Run, error) {
	return s.runs(ctx, "stage='implement' AND (id=? OR parent_run=?) AND id<>?", parent, parent, self)
}

// SubmittedArguments includes validated submissions that paused for lane join or cause checks.
func (s *Store) SubmittedArguments(ctx context.Context, runID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `WITH submissions AS (
 SELECT c.seq,json_extract(c.payload,'$.arguments') AS arguments,
 (SELECT r.payload FROM events r
 WHERE r.run_id=c.run_id AND r.kind='tool_result' AND r.seq>c.seq
 AND json_extract(r.payload,'$.call_id')=json_extract(c.payload,'$.call_id')
 ORDER BY r.seq LIMIT 1) AS result FROM events c
 WHERE c.run_id=? AND c.kind='tool_call' AND json_extract(c.payload,'$.type')='function_call'
 AND json_extract(c.payload,'$.name')='submit')
 SELECT arguments FROM submissions WHERE json_extract(result,'$.submit_checked')=1
 AND json_extract(result,'$.type')='function_call_output' ORDER BY seq`, runID)
	if err != nil {
		return nil, fmt.Errorf("read submitted arguments: %w", err)
	}
	defer rows.Close()
	var args []string
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		args = append(args, raw)
	}
	return args, rows.Err()
}
