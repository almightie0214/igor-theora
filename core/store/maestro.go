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
	ErrTellEmpty      = errors.New("tell text must not be empty")
	ErrTellNotStarted = errors.New("아직 시작하지 않은 Task는 goal update로 spec을 고친다")
)

// Tell records a message on the latest run, without changing task or run state.
func (s *Store) Tell(ctx context.Context, ref graph.TaskRef, text, by string) (err error) {
	if strings.TrimSpace(text) == "" {
		return ErrTellEmpty
	}
	if err := checkBy(by); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tell: %w", err)
	}
	defer rollback(tx, &err)
	if _, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID)); err != nil {
		return err
	}
	var runID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM runs WHERE goal_id=? AND task_id=? ORDER BY id DESC LIMIT 1", ref.GoalID, ref.ID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTellNotStarted
	}
	if err != nil {
		return fmt.Errorf("read tell run: %w", err)
	}
	message := map[string]any{"operator_message": map[string]string{"by": by, "text": text}}
	if err := appendNote(ctx, tx, runID, message, time.Now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tell: %w", err)
	}
	return nil
}

// OperatorMessages returns notes across all runs, ordered by time then seq.
// Seq and RunID identify the trigger even when a note is on an older run.
func (s *Store) OperatorMessages(ctx context.Context, ref graph.TaskRef) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.seq,e.run_id,e.at,e.kind,e.payload
		FROM events e JOIN runs r ON r.id=e.run_id
		WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
		AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.operator_message') END='object'
		ORDER BY e.at,e.seq`, ref.GoalID, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("query operator messages: %w", err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var event Event
		var at string
		if err := rows.Scan(&event.Seq, &event.RunID, &at, &event.Kind, &event.Payload); err != nil {
			return nil, fmt.Errorf("read operator message: %w", err)
		}
		if event.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read operator message time: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

// MaestroRuns includes all outcomes, in run ID order, for result history.
func (s *Store) MaestroRuns(ctx context.Context, ref graph.TaskRef) ([]Run, error) {
	return s.runs(ctx, "goal_id=? AND task_id=? AND stage='maestro'", ref.GoalID, ref.ID)
}

// LastSucceededMaestroRun returns ErrRunNotFound when none has succeeded.
func (s *Store) LastSucceededMaestroRun(ctx context.Context, ref graph.TaskRef) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE goal_id=? AND task_id=? AND stage='maestro' AND status='succeeded' ORDER BY id DESC LIMIT 1", ref.GoalID, ref.ID))
}

// CountMaestroRuns counts every run if failures is empty, or only the supplied
// failure kinds otherwise. The empty failure string selects runs without failure.
func (s *Store) CountMaestroRuns(ctx context.Context, ref graph.TaskRef, failures ...graph.Failure) (int, error) {
	query := "SELECT COUNT(*) FROM runs WHERE goal_id=? AND task_id=? AND stage='maestro'"
	args := []any{ref.GoalID, ref.ID}
	if len(failures) > 0 {
		query += " AND COALESCE(failure,'') IN (" + strings.TrimSuffix(strings.Repeat("?,", len(failures)), ",") + ")"
		for _, failure := range failures {
			args = append(args, failure)
		}
	}
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count maestro runs: %w", err)
	}
	return count, nil
}

// CountAutomaticMaestroRuns excludes human messages, parent queries, and
// failures that are not charged to the Task's automatic run limit.
func (s *Store) CountAutomaticMaestroRuns(ctx context.Context, ref graph.TaskRef) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs r
		WHERE r.goal_id=? AND r.task_id=? AND r.stage='maestro' AND r.status!='running'
		AND COALESCE(r.failure,'') NOT IN ('provider_unavailable','provider_rejected','interrupted')
		AND EXISTS (SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note'
		AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro_trigger.kind') END='automatic')`, ref.GoalID, ref.ID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count automatic maestro runs: %w", err)
	}
	return count, nil
}

// RecordMaestroTrigger keeps the admission reason with the run's evidence.
func (s *Store) RecordMaestroTrigger(ctx context.Context, runID int64, kind string, seq int64, at time.Time, consultOf ...int64) error {
	trigger := map[string]any{"kind": kind, "message_seq": seq}
	if kind == "consult" {
		if len(consultOf) != 1 || consultOf[0] <= 0 {
			return errors.New("consult trigger requires its Maestro run id")
		}
		trigger["consult_of"] = consultOf[0]
	}
	data, err := json.Marshal(map[string]any{"maestro_trigger": trigger})
	if err != nil {
		return err
	}
	return s.AppendEvent(ctx, runID, "note", string(data), at)
}

// consultRunSQL selects consultation runs, including running and permanent
// failures, but not failures whose consultation can be attempted again.
const consultRunSQL = `r.stage='maestro'
 AND COALESCE(r.failure,'') NOT IN ('provider_unavailable','provider_rejected','interrupted')
 AND EXISTS (SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro_trigger.kind') END='consult')`

func (s *Store) CountConsultRuns(ctx context.Context, ref graph.TaskRef, afterRunID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs r WHERE r.goal_id=? AND r.task_id=? AND r.id>? AND `+consultRunSQL, ref.GoalID, ref.ID, afterRunID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count consult runs: %w", err)
	}
	return count, nil
}

func (s *Store) ConsultOf(ctx context.Context, maestroRunID int64) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r
 JOIN runs m ON m.id=? AND m.goal_id=r.goal_id AND m.task_id=r.task_id
 WHERE r.id>m.id AND `+consultRunSQL+` AND EXISTS(SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro_trigger.consult_of') END=m.id))`, maestroRunID).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("read consult origin: %w", err)
	}
	return found, nil
}

// RunRequestOpen finds an unconsumed command request on the current blocking
// run. Approval alone does not consume it; denial or a result does.
func (s *Store) RunRequestOpen(ctx context.Context, ref graph.TaskRef) (bool, error) {
	var open bool
	err := s.db.QueryRowContext(ctx, `WITH blocking AS (
 SELECT CASE WHEN r.stage='gate' AND r.failure='merged_gate_failed' THEN
 COALESCE((SELECT m.id FROM runs m WHERE m.goal_id=r.goal_id AND m.task_id=r.task_id
 AND m.stage='merge' AND m.attempt=r.attempt AND m.round=r.round AND m.id<r.id ORDER BY m.id DESC LIMIT 1),r.id)
 ELSE r.id END AS id FROM runs r WHERE r.goal_id=? AND r.task_id=?
 AND r.stage!='maestro' AND COALESCE(r.failure,'')!='' ORDER BY r.id DESC LIMIT 1)
 SELECT EXISTS(SELECT 1 FROM events q JOIN blocking b ON b.id=q.run_id WHERE q.kind='note'
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.run_request') END='object'
 AND NOT EXISTS(SELECT 1 FROM events e WHERE e.run_id=q.run_id AND e.kind='note' AND json_valid(e.payload) AND (
 (json_extract(e.payload,'$.run_approval.request')=q.seq AND json_extract(e.payload,'$.run_approval.approve')=0)
 OR json_extract(e.payload,'$.run_result.request')=q.seq)))`, ref.GoalID, ref.ID).Scan(&open)
	if err != nil {
		return false, fmt.Errorf("read open run request: %w", err)
	}
	return open, nil
}

// FinishConsultReply publishes the decision and its message atomically.
func (s *Store) FinishConsultReply(ctx context.Context, runID int64, result string, usage Usage, text string) error {
	if strings.TrimSpace(text) == "" {
		return ErrTellEmpty
	}
	var value struct{ Action, Text string }
	if json.Unmarshal([]byte(result), &value) != nil || value.Action != "reply" || value.Text != text {
		return errors.New("consult reply requires matching reply result JSON")
	}
	return s.finishConsult(ctx, runID, "succeeded", "", result, usage, "designer", text)
}

func (s *Store) FinishConsultFailure(ctx context.Context, runID int64, failure graph.Failure, usage Usage) error {
	switch failure {
	case graph.BudgetExhausted, graph.NoProgress, graph.CompactionFailed, graph.ToolDenied, graph.InternalError:
	default:
		return fmt.Errorf("not a permanent consult failure: %q", failure)
	}
	result, err := json.Marshal(map[string]any{"failure": failure})
	if err != nil {
		return err
	}
	return s.finishConsult(ctx, runID, "failed", failure, string(result), usage, "engine", "consult failed: "+string(failure))
}

func (s *Store) finishConsult(ctx context.Context, runID int64, status string, failure graph.Failure, result string, usage Usage, by, text string) (err error) {
	if err := checkRunFinish(status, failure, usage); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin consult finish: %w", err)
	}
	defer rollback(tx, &err)
	now := time.Now()
	if err = finishRun(ctx, tx, runID, status, failure, result, usage, now); err != nil {
		return err
	}
	var consult bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r WHERE r.id=? AND `+consultRunSQL+`)`, runID).Scan(&consult); err != nil {
		return fmt.Errorf("read closing consult: %w", err)
	}
	if !consult {
		return errors.New("run is not a consultation")
	}
	if err = appendNote(ctx, tx, runID, map[string]any{"operator_message": map[string]string{"by": by, "text": text}}, now); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit consult finish: %w", err)
	}
	return nil
}

// MaestroLimitSeq returns the latest limit note's seq, or zero when absent.
// Use events.seq, not run IDs, to compare this with a Maestro run's last event.
func (s *Store) MaestroLimitSeq(ctx context.Context, ref graph.TaskRef) (int64, error) {
	var seq int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.seq),0)
		FROM events e JOIN runs r ON r.id=e.run_id
		WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
		AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached'`, ref.GoalID, ref.ID).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("read maestro limit note: %w", err)
	}
	return seq, nil
}
