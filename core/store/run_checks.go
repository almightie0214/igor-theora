package store

import (
	"context"
	"fmt"
)

// RunCommandRecord only returns recorded Theora run executions, never native CLI tools.
func (s *Store) RunCommandRecord(ctx context.Context, runID int64, callID string) (seq int64, payload string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT e.seq,e.payload FROM events e
 WHERE e.run_id=? AND e.kind='tool_result' AND json_extract(e.payload,'$.call_id')=?
 AND json_type(e.payload,'$.run_check')='object'
 AND EXISTS(SELECT 1 FROM events c WHERE c.run_id=e.run_id AND c.kind='tool_call'
 AND c.seq<e.seq AND json_extract(c.payload,'$.call_id')=? AND json_extract(c.payload,'$.name')='run')
 ORDER BY e.seq DESC LIMIT 1`, runID, callID, callID).Scan(&seq, &payload)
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
 (SELECT json_extract(r.payload,'$.output') FROM events r
 WHERE r.run_id=c.run_id AND r.kind='tool_result' AND r.seq>c.seq
 AND json_extract(r.payload,'$.call_id')=json_extract(c.payload,'$.call_id')
 ORDER BY r.seq LIMIT 1) AS output FROM events c
 WHERE c.run_id=? AND c.kind='tool_call' AND json_extract(c.payload,'$.name')='submit')
 SELECT arguments FROM submissions WHERE output NOT LIKE 'submit rejected:%'
 AND output NOT LIKE 'tool_error:%' ORDER BY seq`, runID)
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
