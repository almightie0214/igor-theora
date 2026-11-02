package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrTaskInputStopped = errors.New("task input request stopped")

type TaskInput struct {
	ID         int64
	Kind, Body string
}

// A human answer keeps its question and accepting design turn, including answers
// written by design runs outside the Task's run tree.
const taskInputProjection = `SELECT i.id,i.kind,CASE WHEN i.kind='human_answer'
 THEN printf('Human question %d (run %d):
%s
%s
%s

%s

Human answer:
%s',i.source_question,q.advisor_run,q.summary,q.reason,q.instruction,
 CASE WHEN i.source_turn IS NULL THEN printf('Answer source input %d:',i.id)
 ELSE printf('Answer source turn %d (run %d):
%s',i.source_turn,COALESCE(answer.run_id,0),answer.text) END,i.body)
 WHEN origin.parent_run IS NOT NULL AND child.stage='advisor'
 THEN printf('lane run %d / decision D%d / advisor run %d\n%s',origin.id,i.source_decision,child.id,i.body) ELSE i.body END
 FROM task_inputs i LEFT JOIN human_questions q ON q.id=i.source_question
 LEFT JOIN design_turns answer ON answer.id=i.source_turn
 LEFT JOIN runs child ON child.id=i.source_run LEFT JOIN runs origin ON origin.id=child.parent_run `

// An input consumed by an implement run that this attempt interrupted or failed is delivered again; a retry or
// reopen starts a new execution and keeps its own delivery. Delivery and consumption share this predicate.
const taskInputRedeliverable = `(i.delivered_run IS NULL OR EXISTS(SELECT 1 FROM runs delivered
 WHERE delivered.id=i.delivered_run AND delivered.id>COALESCE((SELECT MAX(b.id) FROM runs b JOIN events e ON e.run_id=b.id
  AND e.kind='note' WHERE b.goal_id=i.goal_id AND b.task_id=i.task_id
  AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.action') END IN ('retry','reopen')),0)
 AND delivered.stage='implement' AND delivered.status IN ('interrupted','failed')))`

func (s *Store) PendingTaskInputs(ctx context.Context, runID int64) ([]TaskInput, error) {
	return s.taskInputRows(ctx, taskInputProjection+`JOIN runs r ON r.goal_id=i.goal_id AND r.task_id=i.task_id
 WHERE r.id=? AND `+taskInputWaitScope+`
 AND `+taskInputRedeliverable+` ORDER BY i.id`, runID)
}

func (s *Store) TaskInputHistory(ctx context.Context, ref graph.TaskRef) ([]TaskInput, error) {
	return s.taskInputRows(ctx, taskInputProjection+`WHERE i.goal_id=? AND i.task_id=? ORDER BY i.id`, ref.GoalID, ref.ID)
}

func (s *Store) taskInputRows(ctx context.Context, query string, args ...any) (inputs []TaskInput, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query task inputs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var input TaskInput
		if err := rows.Scan(&input.ID, &input.Kind, &input.Body); err != nil {
			return nil, fmt.Errorf("read task input: %w", err)
		}
		inputs = append(inputs, input)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for n := range inputs {
		decision, err := decisionInputSource(ctx, tx, inputs[n].ID)
		if err != nil {
			return nil, err
		}
		if decision != 0 {
			inputs[n].Body = fmt.Sprintf("decision D%d / input %d\n%s", decision, inputs[n].ID, inputs[n].Body)
		}
	}
	return inputs, tx.Commit()
}

func (s *Store) AppendTaskRequest(ctx context.Context, runID int64, payload string, ids []int64, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task request: %w", err)
	}
	defer rollback(tx, &err)
	var goal, task string
	var admitted bool
	if err := tx.QueryRowContext(ctx, `SELECT r.goal_id,r.task_id,
 t.execution_selected=1 AND t.status='running' AND t.pause_reason<>'user_stop' FROM runs r
 JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE r.id=? AND r.stage='implement' AND r.status='running' AND r.attempt=t.attempt`, runID).Scan(&goal, &task, &admitted); err != nil {
		return fmt.Errorf("read current implementation: %w", err)
	}
	if !admitted {
		return ErrTaskInputStopped
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'model_request',?)`, runID, timestamp(at), payload); err != nil {
		return fmt.Errorf("append task request: %w", err)
	}
	for _, id := range ids {
		result, failure := tx.ExecContext(ctx, `UPDATE task_inputs AS i SET delivered_run=?
 WHERE i.id=? AND i.goal_id=? AND i.task_id=? AND `+taskInputRedeliverable, runID, id, goal, task)
		if err := affected(result, failure, "mark task input delivered"); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE answer_waits SET ended_at=? WHERE ended_at IS NULL AND
  (run_id=? OR question_id IN (SELECT source_question FROM task_inputs WHERE delivered_run=?))`, timestamp(at), runID, runID); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task request: %w", err)
	}
	return nil
}
