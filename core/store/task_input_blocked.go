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
	ErrBlockedInputChanged = errors.New("blocked input no longer matches current blocker")
	ErrBlockedInputClaimed = errors.New("blocked input is claimed by another maestro run")
)

type BlockedInput struct {
	TaskInput
	SourceEvent, BlockingRun int64
	Reason                   string
	At                       time.Time
}

func (s *Store) TaskInputsActive(ctx context.Context) (bool, error) {
	var found, active bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('run_control') WHERE name='task_inputs_active')`).Scan(&found); err != nil || !found {
		return false, err
	}
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT task_inputs_active FROM run_control WHERE id=1),0)`).Scan(&active)
	return active, err
}

// A nested integration gate identifies the enclosing merge as the blocker.
const blockedInputSQL = `WITH blocker AS (
 SELECT CASE WHEN b.stage='gate' AND b.failure='merged_gate_failed' THEN
 (SELECT id FROM runs m WHERE m.goal_id=b.goal_id AND m.task_id=b.task_id
 AND m.stage='merge' AND m.attempt=b.attempt AND m.round=b.round AND m.id<b.id ORDER BY id DESC LIMIT 1)
 ELSE b.id END AS id FROM runs b WHERE b.goal_id=? AND b.task_id=?
 AND b.stage!='maestro' AND COALESCE(b.failure,'')!='' ORDER BY b.id DESC LIMIT 1
 ) SELECT i.id,i.kind,i.body,i.source_event,t.blocked_reason,i.created_at
 FROM task_inputs i JOIN tasks t ON t.goal_id=i.goal_id AND t.id=i.task_id
 JOIN blocker b ON b.id=? JOIN run_control c ON c.id=1 AND c.task_inputs_active=1
 WHERE i.goal_id=? AND i.task_id=? AND t.status='blocked'
 AND t.blocked_reason NOT LIKE 'closed: %' AND t.blocked_reason NOT LIKE 'needs_input: %'
 AND i.kind='tell' AND i.maestro_run IS NULL AND i.source_run>=b.id
 AND (EXISTS(SELECT 1 FROM events e JOIN runs h ON h.id=e.run_id
 WHERE h.goal_id=i.goal_id AND h.task_id=i.task_id AND h.id>=b.id
 AND e.seq<i.source_event AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.maestro' END='limit reached')
 OR EXISTS(SELECT 1 FROM runs h WHERE h.goal_id=i.goal_id AND h.task_id=i.task_id
 AND h.id>b.id AND h.id<=i.source_run AND ` + maestroHumanEscalate + `
 AND NOT EXISTS(SELECT 1 FROM events e WHERE e.run_id=h.id AND e.seq>=i.source_event
 AND NOT (e.kind='note' AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.operator_message') END='object'))))
 ORDER BY (SELECT COUNT(*)>=3 FROM runs r JOIN events e ON e.run_id=r.id
 WHERE r.stage='maestro' AND r.status!='running'
 AND COALESCE(r.failure,'') NOT IN ('','provider_unavailable','provider_rejected','interrupted')
 AND e.kind='note' AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.maestro_trigger.input_id' END=i.id),i.id LIMIT 1`

func (s *Store) BlockedTaskInput(ctx context.Context, ref graph.TaskRef, blockingRun int64) (*BlockedInput, error) {
	return blockedTaskInput(ctx, s.db, ref, blockingRun)
}

func blockedTaskInput(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ref graph.TaskRef, blockingRun int64) (*BlockedInput, error) {
	input := &BlockedInput{BlockingRun: blockingRun}
	var at string
	err := q.QueryRowContext(ctx, blockedInputSQL, ref.GoalID, ref.ID, blockingRun, ref.GoalID, ref.ID).Scan(&input.ID, &input.Kind, &input.Body, &input.SourceEvent, &input.Reason, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read blocked input: %w", err)
	}
	input.At, err = time.Parse(time.RFC3339, at)
	return input, err
}

func (s *Store) BindBlockedInput(ctx context.Context, runID, inputID, blockingRun int64, reason string, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", runID))
	if err != nil {
		return err
	}
	if run.Stage != "maestro" || run.Status != "running" {
		return fmt.Errorf("blocked input requires an open maestro run")
	}
	input, err := blockedTaskInput(ctx, tx, graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}, blockingRun)
	if err != nil {
		return err
	}
	if input == nil || input.ID != inputID || input.Reason != reason {
		return ErrBlockedInputChanged
	}
	if err := checkBlockedClaim(ctx, tx, runID, inputID); err != nil {
		return err
	}
	if err := appendNote(ctx, tx, runID, map[string]any{"maestro_trigger": map[string]any{"kind": "message", "message_seq": input.SourceEvent, "input_id": inputID, "blocking_run": blockingRun, "blocked_reason": reason}}, at); err != nil {
		return err
	}
	return tx.Commit()
}

func checkBlockedClaim(ctx context.Context, tx *sql.Tx, runID, inputID int64) error {
	var claimed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.id!=? AND r.stage='maestro' AND r.status='running' AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.maestro_trigger.input_id' END=?)`, runID, inputID).Scan(&claimed)
	if err != nil {
		return err
	}
	if claimed {
		return ErrBlockedInputClaimed
	}
	return nil
}

func (s *Store) ApplyBlockedInput(ctx context.Context, runID, inputID int64, action, reason string, data []byte) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", runID))
	if err != nil {
		return err
	}
	var consumed sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT maestro_run FROM task_inputs WHERE id=? AND goal_id=? AND task_id=?`, inputID, run.GoalID, run.TaskID).Scan(&consumed); err != nil {
		return err
	}
	if consumed.Valid && consumed.Int64 == runID {
		return nil
	}
	if run.Stage != "maestro" || run.Status != "running" || consumed.Valid {
		return fmt.Errorf("blocked input is not available to this run")
	}
	task, err := currentBlockedTask(ctx, tx, run, inputID)
	if err != nil {
		return err
	}
	if err := blockedAction(ctx, tx, task, action, reason, data); err != nil {
		return err
	}
	if action == "update_goal" || action == "add_goal" {
		return tx.Commit()
	}
	if err := markBlockedAction(ctx, tx, runID, inputID, action, reason); err != nil {
		return err
	}
	return tx.Commit()
}

func markBlockedAction(ctx context.Context, tx *sql.Tx, runID, inputID int64, action, reason string) error {
	result := map[string]string{"action": action}
	if action == "reply" {
		result["text"] = reason
	} else if reason != "" {
		result["reason"] = reason
	}
	if action == "escalate" {
		result["to"] = "human"
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_inputs SET maestro_run=? WHERE id=?`, runID, inputID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE runs SET result=? WHERE id=?`, string(encoded), runID)
	return err
}

func currentBlockedTask(ctx context.Context, tx *sql.Tx, run Run, inputID int64) (graph.Task, error) {
	var blocking int64
	var reason string
	if err := tx.QueryRowContext(ctx, `SELECT payload->>'$.maestro_trigger.blocking_run',payload->>'$.maestro_trigger.blocked_reason'
 FROM events WHERE run_id=? AND kind='note' AND json_valid(payload) AND payload->>'$.maestro_trigger.input_id'=? ORDER BY seq LIMIT 1`, run.ID, inputID).Scan(&blocking, &reason); err != nil {
		return graph.Task{}, err
	}
	ref := graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}
	input, err := blockedTaskInput(ctx, tx, ref, blocking)
	if err != nil {
		return graph.Task{}, err
	}
	if input == nil || input.ID != inputID || input.Reason != reason {
		return graph.Task{}, ErrBlockedInputChanged
	}
	if err := checkBlockedClaim(ctx, tx, run.ID, inputID); err != nil {
		return graph.Task{}, err
	}
	return scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
}

func blockedAction(ctx context.Context, tx *sql.Tx, task graph.Task, action, reason string, data []byte) error {
	switch action {
	case "retry":
		count, err := countMaestroRetries(ctx, tx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
		if err != nil {
			return err
		}
		if count >= 2 {
			return fmt.Errorf("maestro retry limit reached: this Task has already been retried twice")
		}
		return retryTask(ctx, tx, task, "maestro", reason)
	case "grant_budget":
		return grantBudget(ctx, tx, task, reason, "maestro")
	case "close_goal":
		_, err := closeGoal(ctx, tx, task.GoalID, reason, "maestro")
		return err
	case "update_goal":
		patch, err := graph.ParseGoalPatch(data)
		if err != nil {
			return err
		}
		if patch.ID != task.GoalID {
			return fmt.Errorf("update_goal must target this Task's Goal %q", task.GoalID)
		}
		_, err = updateGoalTx(ctx, tx, data, "maestro", false)
		return err
	case "add_goal":
		goal, tasks, edges, err := graph.ParseGoalSpec(data)
		if err != nil {
			return err
		}
		return addGoalTx(ctx, tx, goal, tasks, edges, false)
	case "reply", "escalate":
		if strings.TrimSpace(reason) == "" {
			return fmt.Errorf("blocked action reason must not be empty")
		}
		return nil
	default:
		return fmt.Errorf("unsupported blocked input action %q", action)
	}
}
