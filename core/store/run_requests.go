package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var (
	ErrRunRequestDecided = errors.New("run request already decided")
	ErrRunRequestExpired = errors.New("run request expired")
)

// RunRequest is identified by its note seq, not the reusable attempt number.
type RunRequest struct {
	Seq, RunID, MaestroRun int64
	Task                   graph.TaskRef
	Argv                   []string
	Reason, By, Worktree   string
	Approval               *bool
	Result                 *RunResult
}

type RunResult struct {
	Request    int64  `json:"request"`
	Exit       int    `json:"exit"`
	Output     string `json:"output"`
	Error      string `json:"error"`
	DurationMS int64  `json:"duration_ms"`
}

// This matches engine.MaestroBlockingRun, including the outer merge of a
// failed integration gate. The enclosing query supplies the request run r.
const requestBlockingSQL = `(SELECT CASE WHEN b.stage='gate' AND b.failure='merged_gate_failed' THEN
 COALESCE((SELECT m.id FROM runs m WHERE m.goal_id=b.goal_id AND m.task_id=b.task_id
 AND m.stage='merge' AND m.attempt=b.attempt AND m.round=b.round AND m.id<b.id ORDER BY m.id DESC LIMIT 1),b.id)
 ELSE b.id END FROM runs b WHERE b.goal_id=r.goal_id AND b.task_id=r.task_id
 AND b.stage!='maestro' AND COALESCE(b.failure,'')!='' ORDER BY b.id DESC LIMIT 1)`

const requestNotesSQL = ` FROM events q JOIN runs r ON r.id=q.run_id
 WHERE q.kind='note' AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.run_request') END='object'`

const requestValidSQL = `SELECT EXISTS(SELECT 1` + requestNotesSQL + `
 AND q.seq=? AND r.id=` + requestBlockingSQL + ` AND EXISTS(SELECT 1 FROM tasks t
 WHERE t.goal_id=r.goal_id AND t.id=r.task_id AND t.status='blocked'
 AND substr(COALESCE(t.blocked_reason,''),1,8)!='closed: '))`

func runRequestValid(row *sql.Row) error {
	var valid bool
	if err := row.Scan(&valid); err != nil {
		return fmt.Errorf("check run request validity: %w", err)
	}
	if !valid {
		return ErrRunRequestExpired
	}
	return nil
}

// RunRequestValid is also used immediately before executing an approved argv.
func (s *Store) RunRequestValid(ctx context.Context, seq int64) error {
	return runRequestValid(s.db.QueryRowContext(ctx, requestValidSQL, seq))
}

func (s *Store) beginRunRequest(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin run request: %w", err)
	}
	// Acquire writer authority before inspecting decisions, including across
	// independently opened stores. A deferred read cannot safely upgrade later.
	if _, err := tx.ExecContext(ctx, "UPDATE run_control SET id=id WHERE id=1"); err != nil {
		return nil, errors.Join(fmt.Errorf("lock run request: %w", err), tx.Rollback())
	}
	return tx, nil
}

func (s *Store) RequestRun(ctx context.Context, ref graph.TaskRef, maestroRunID int64, argv []string, reason, by string) (err error) {
	if by != "maestro" {
		return ErrInvalidBy
	}
	if err := checkRunArgv(argv, reason); err != nil {
		return err
	}
	tx, err := s.beginRunRequest(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	var runID int64
	err = tx.QueryRowContext(ctx, `SELECT `+requestBlockingSQL+` FROM runs r
 WHERE r.id=? AND r.goal_id=? AND r.task_id=? AND r.stage='maestro'`, maestroRunID, ref.GoalID, ref.ID).Scan(&runID)
	if err != nil {
		return fmt.Errorf("request_run requires a Maestro and blocking run: %w", err)
	}
	var open bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+requestNotesSQL+` AND (r.id=? OR json_extract(q.payload,'$.run_request.maestro_run')=?)
 AND NOT EXISTS(SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note' AND json_valid(e.payload)
 AND (json_extract(e.payload,'$.run_approval.request')=q.seq OR json_extract(e.payload,'$.run_result.request')=q.seq)))`, runID, maestroRunID).Scan(&open)
	if err != nil {
		return fmt.Errorf("read existing run request: %w", err)
	}
	if open {
		return errors.New("blocking run already has an undecided request")
	}
	payload := map[string]any{"run_request": map[string]any{"argv": argv, "reason": reason, "by": by, "maestro_run": maestroRunID}}
	if err := appendNote(ctx, tx, runID, payload, time.Now()); err != nil {
		return err
	}
	return tx.Commit()
}

func checkRunArgv(argv []string, reason string) error {
	if len(argv) == 0 || len(argv) > 32 || strings.TrimSpace(reason) == "" {
		return errors.New("request_run requires 1–32 arguments and a reason")
	}
	size := 0
	for _, arg := range argv {
		if arg == "" {
			return errors.New("request_run arguments must not be empty")
		}
		size += len(arg)
	}
	if size > 4096 {
		return errors.New("request_run argv exceeds 4 KiB")
	}
	return nil
}

const requestColumnsSQL = `SELECT q.seq,r.id,r.goal_id,r.task_id,COALESCE(r.worktree,''),json_extract(q.payload,'$.run_request'),
 (SELECT json_extract(e.payload,'$.run_approval.approve') FROM events e WHERE e.run_id=r.id AND e.kind='note' AND json_valid(e.payload) AND json_extract(e.payload,'$.run_approval.request')=q.seq ORDER BY e.seq LIMIT 1),
 (SELECT json_extract(e.payload,'$.run_result') FROM events e WHERE e.run_id=r.id AND e.kind='note' AND json_valid(e.payload) AND json_extract(e.payload,'$.run_result.request')=q.seq ORDER BY e.seq LIMIT 1)`

func scanRunRequest(row interface{ Scan(...any) error }) (RunRequest, error) {
	var request RunRequest
	var raw string
	var approval sql.NullBool
	var result sql.NullString
	if err := row.Scan(&request.Seq, &request.RunID, &request.Task.GoalID, &request.Task.ID, &request.Worktree, &raw, &approval, &result); err != nil {
		return request, fmt.Errorf("read run request: %w", err)
	}
	var value struct {
		Argv       []string
		Reason, By string
		MaestroRun int64 `json:"maestro_run"`
	}
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return request, fmt.Errorf("decode run request: %w", err)
	}
	request.Argv, request.Reason, request.By, request.MaestroRun = value.Argv, value.Reason, value.By, value.MaestroRun
	if approval.Valid {
		request.Approval = &approval.Bool
	}
	if result.Valid {
		request.Result = &RunResult{}
		if err := json.Unmarshal([]byte(result.String), request.Result); err != nil {
			return request, fmt.Errorf("decode run result: %w", err)
		}
	}
	return request, nil
}

// RunRequests includes undecided, approved, denied and completed requests.
func (s *Store) RunRequests(ctx context.Context, ref graph.TaskRef) ([]RunRequest, error) {
	return s.runRequests(ctx, ` AND r.goal_id=? AND r.task_id=?`, ref.GoalID, ref.ID)
}

// PendingRunRequests deliberately includes expired approvals: the executor
// must record an expired result on the original run rather than lose the job.
func (s *Store) PendingRunRequests(ctx context.Context) ([]RunRequest, error) {
	return s.runRequests(ctx, ` AND EXISTS(SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note' AND json_valid(e.payload)
 AND json_extract(e.payload,'$.run_approval.request')=q.seq AND json_extract(e.payload,'$.run_approval.approve')=1)
 AND NOT EXISTS(SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note' AND json_valid(e.payload) AND json_extract(e.payload,'$.run_result.request')=q.seq)`)
}

func (s *Store) runRequests(ctx context.Context, where string, args ...any) ([]RunRequest, error) {
	rows, err := s.db.QueryContext(ctx, requestColumnsSQL+requestNotesSQL+where+` ORDER BY r.id,q.seq`, args...)
	if err != nil {
		return nil, fmt.Errorf("query run requests: %w", err)
	}
	defer rows.Close()
	var requests []RunRequest
	for rows.Next() {
		request, err := scanRunRequest(rows)
		if err != nil {
			return nil, err
		}
		requests = append(requests, request)
	}
	return requests, rows.Err()
}

func (s *Store) ApproveRun(ctx context.Context, ref graph.TaskRef, seq int64, approve bool, by string) (err error) {
	if by != "human" {
		return ErrInvalidBy
	}
	tx, err := s.beginRunRequest(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	request, err := scanRunRequest(tx.QueryRowContext(ctx, requestColumnsSQL+requestNotesSQL+` AND q.seq=? AND r.goal_id=? AND r.task_id=?`, seq, ref.GoalID, ref.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRunRequestExpired
	}
	if err != nil {
		return err
	}
	if request.Approval != nil || request.Result != nil {
		return ErrRunRequestDecided
	}
	if err := runRequestValid(tx.QueryRowContext(ctx, requestValidSQL, seq)); err != nil {
		return err
	}
	now := time.Now()
	if err := appendNote(ctx, tx, request.RunID, map[string]any{"run_approval": map[string]any{"request": seq, "approve": approve, "by": by}}, now); err != nil {
		return err
	}
	if !approve {
		argv, err := json.Marshal(request.Argv)
		if err != nil {
			return err
		}
		if err := appendRunMessage(ctx, tx, ref, "human", "명령 승인 거부: "+string(argv), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func appendRunMessage(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, by, text string, now time.Time) error {
	var latest int64
	if err := tx.QueryRowContext(ctx, "SELECT MAX(id) FROM runs WHERE goal_id=? AND task_id=?", ref.GoalID, ref.ID).Scan(&latest); err != nil {
		return fmt.Errorf("read run message destination: %w", err)
	}
	return appendNote(ctx, tx, latest, map[string]any{"operator_message": map[string]string{"by": by, "text": text}}, now)
}

// RecordRunResult keeps completion and the next Maestro trigger indivisible.
// It accepts expired approvals so execution can report why it did not run.
func (s *Store) RecordRunResult(ctx context.Context, ref graph.TaskRef, seq int64, result RunResult) (err error) {
	tx, err := s.beginRunRequest(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	request, err := scanRunRequest(tx.QueryRowContext(ctx, requestColumnsSQL+requestNotesSQL+` AND q.seq=? AND r.goal_id=? AND r.task_id=?`, seq, ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	if request.Result != nil {
		return ErrRunRequestDecided
	}
	if request.Approval == nil || !*request.Approval {
		return errors.New("run result requires an approved request")
	}
	now := time.Now()
	result.Request = seq
	if err := appendNote(ctx, tx, request.RunID, map[string]any{"run_result": result}, now); err != nil {
		return err
	}
	argv, err := json.Marshal(request.Argv)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("# Approved run\nargv: %s\n[exit %d]\n%s", argv, result.Exit, result.Output)
	if result.Error != "" {
		text += "\nerror: " + result.Error
	}
	if err := appendRunMessage(ctx, tx, ref, "engine", text, now); err != nil {
		return err
	}
	return tx.Commit()
}
