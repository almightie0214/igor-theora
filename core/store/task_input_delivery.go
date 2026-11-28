package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrTaskInputStopped = errors.New("task input request stopped")

type TaskInput struct {
	ID         int64
	Kind, Body string
}

type GoalTaskInput struct {
	TaskID string
	TaskInput
}

type TaskInputState struct {
	ID         int64         `json:"id"`
	Kind       string        `json:"kind"`
	Question   int64         `json:"question"`
	At         time.Time     `json:"at"`
	Body       string        `json:"body,omitempty"`
	SourceTurn int64         `json:"source_turn,omitempty"`
	Source     *AnswerSource `json:"source,omitempty"`
}

type TaskRequestInput struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Question int64  `json:"question"`
}

type pendingInputQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// PendingTaskInputsByTask reads board metadata without loading input bodies.
func (s *Store) PendingTaskInputsByTask(ctx context.Context) (map[string][]TaskInputState, error) {
	return pendingInputStates(ctx, s.db, "''", "0", "")
}

func (s *Store) TaskPendingInputs(ctx context.Context, ref graph.TaskRef) (inputs []TaskInputState, err error) {
	if ref.GoalID == "" || ref.ID == "" {
		return nil, fmt.Errorf("pending inputs require a single task")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	byTask, err := pendingInputStates(ctx, tx, "body", "COALESCE(source_turn,0)", " AND goal_id=? AND task_id=?", ref.GoalID, ref.ID)
	if err != nil {
		return nil, err
	}
	inputs = byTask[ref.GoalID+"/"+ref.ID]
	if inputs == nil {
		inputs = []TaskInputState{}
	}
	for i := range inputs {
		if inputs[i].Kind != "human_answer" || inputs[i].SourceTurn == 0 {
			continue
		}
		src, err := optionalAnswerSource(ctx, tx, ref.GoalID, inputs[i].ID)
		if err != nil {
			return nil, err
		}
		inputs[i].Source = src
	}
	return inputs, tx.Commit()
}

func pendingInputStates(ctx context.Context, q pendingInputQueryer, body, turn, filter string, args ...any) (map[string][]TaskInputState, error) {
	rows, err := q.QueryContext(ctx, `SELECT goal_id,task_id,id,kind,COALESCE(source_question,0),created_at,`+body+`,`+turn+`
 FROM task_inputs WHERE delivered_run IS NULL`+filter+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query pending input states: %w", err)
	}
	defer rows.Close()
	out := map[string][]TaskInputState{}
	for rows.Next() {
		var goal, task, at string
		var input TaskInputState
		if err := rows.Scan(&goal, &task, &input.ID, &input.Kind, &input.Question, &at, &input.Body, &input.SourceTurn); err != nil {
			return nil, fmt.Errorf("read pending input state: %w", err)
		}
		if input.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read pending input time: %w", err)
		}
		key := goal + "/" + task
		out[key] = append(out[key], input)
	}
	return out, rows.Err()
}

// A chat human answer delivers the designer interpretation with the Goal chat location,
// leaving the human's words to read_goal_chat; direct Tell answers keep Human answer.
const taskInputBodyExpr = `CASE
 WHEN i.kind='human_answer' AND i.source_turn IS NOT NULL THEN printf('Human question %d (run %d):
%s
%s
%s

%s

Designer interpretation (not a human decision; anything absent from the human''s words is undecided):
%s',i.source_question,q.advisor_run,q.summary,q.reason,q.instruction,
 CASE WHEN answer.id IS NULL THEN printf('Answer source: Goal chat turn %d is no longer stored (Task input %d); the human''s words are unavailable. Treat the interpretation as undecided and ask again if needed.',i.source_turn,i.id)
 ELSE printf('Answer source: Goal chat %d, turns %d..%d (Task input %d). The human''s words are not in this input; read them with read_goal_chat {"input": %d}. Only the human''s words decide.',answer.chat_id,COALESCE(qturn.id,i.source_turn),i.source_turn,i.id,i.id) END,i.body)
 WHEN i.kind='human_answer' THEN printf('Human question %d (run %d):
%s
%s
%s

Answer source input %d:

Human answer:
%s',i.source_question,q.advisor_run,q.summary,q.reason,q.instruction,i.id,i.body)
 WHEN origin.parent_run IS NOT NULL AND child.stage='advisor'
 THEN printf('lane run %d / decision D%d / advisor run %d\n%s',origin.id,i.source_decision,child.id,i.body) ELSE i.body END`

const taskInputFrom = ` FROM task_inputs i LEFT JOIN human_questions q ON q.id=i.source_question
 LEFT JOIN design_turns answer ON answer.id=i.source_turn
 LEFT JOIN design_turns qturn ON qturn.task_question_seq IS NOT NULL AND qturn.task_question_seq=i.source_question AND qturn.chat_id=answer.chat_id AND qturn.id<=answer.id
 LEFT JOIN runs child ON child.id=i.source_run LEFT JOIN runs origin ON origin.id=child.parent_run `

const taskInputProjection = `SELECT i.id,i.kind,` + taskInputBodyExpr + taskInputFrom

func (s *Store) PendingTaskInputs(ctx context.Context, runID int64) ([]TaskInput, error) {
	return s.taskInputRows(ctx, taskInputProjection+`JOIN runs r ON r.goal_id=i.goal_id AND r.task_id=i.task_id
 WHERE r.id=? AND `+taskInputWaitScope+`
 AND i.delivered_run IS NULL ORDER BY i.id`, runID)
}

// ReleaseTaskInputs drops the delivery marks of the runs whose conversation a restart discards.
func (s *Store) ReleaseTaskInputs(ctx context.Context, runIDs []int64) error {
	if len(runIDs) == 0 {
		return nil
	}
	args := make([]any, len(runIDs))
	for i, id := range runIDs {
		args[i] = id
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE task_inputs SET delivered_run=NULL WHERE delivered_run IN (`+placeholders(len(runIDs))+`)`, args...); err != nil {
		return fmt.Errorf("release task inputs: %w", err)
	}
	return nil
}

func (s *Store) TaskInputHistory(ctx context.Context, ref graph.TaskRef) ([]TaskInput, error) {
	return s.taskInputRows(ctx, taskInputProjection+`WHERE i.goal_id=? AND i.task_id=? ORDER BY i.id`, ref.GoalID, ref.ID)
}

// TaskChatAnswerInputs reads all Goal chat human answers for one Task without changing delivery state.
func (s *Store) TaskChatAnswerInputs(ctx context.Context, ref graph.TaskRef) ([]TaskInput, error) {
	return s.taskInputRows(ctx, taskInputProjection+`WHERE i.goal_id=? AND i.task_id=? AND i.kind='human_answer' AND i.source_turn IS NOT NULL ORDER BY i.id`, ref.GoalID, ref.ID)
}

// GoalChatAnswerInputs reads all Goal chat human answers across a Goal without changing delivery state.
func (s *Store) GoalChatAnswerInputs(ctx context.Context, goalID string) (inputs []GoalTaskInput, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, `SELECT i.task_id,i.id,i.kind,`+taskInputBodyExpr+taskInputFrom+`WHERE i.goal_id=? AND i.kind='human_answer' AND i.source_turn IS NOT NULL ORDER BY i.id`, goalID)
	if err != nil {
		return nil, fmt.Errorf("query goal chat answer inputs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var input GoalTaskInput
		if err := rows.Scan(&input.TaskID, &input.ID, &input.Kind, &input.Body); err != nil {
			return nil, fmt.Errorf("read goal chat answer input: %w", err)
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
		if err := prefixTaskInputDecision(ctx, tx, &inputs[n].TaskInput); err != nil {
			return nil, err
		}
	}
	return inputs, tx.Commit()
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
		if err := prefixTaskInputDecision(ctx, tx, &inputs[n]); err != nil {
			return nil, err
		}
	}
	return inputs, tx.Commit()
}

func prefixTaskInputDecision(ctx context.Context, tx *sql.Tx, input *TaskInput) error {
	decision, err := decisionInputSource(ctx, tx, input.ID)
	if err != nil {
		return err
	}
	if decision != 0 {
		input.Body = fmt.Sprintf("decision D%d / input %d\n%s", decision, input.ID, input.Body)
	}
	return nil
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
	if len(ids) > 0 {
		payload, err = deliverRequestInputs(ctx, tx, runID, goal, task, payload, ids)
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'model_request',?)`, runID, timestamp(at), payload); err != nil {
		return fmt.Errorf("append task request: %w", err)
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

func deliverRequestInputs(ctx context.Context, tx *sql.Tx, runID int64, goal, task, payload string, ids []int64) (string, error) {
	inputs := make([]TaskRequestInput, 0, len(ids))
	for _, id := range ids {
		var input TaskRequestInput
		err := tx.QueryRowContext(ctx, `UPDATE task_inputs SET delivered_run=?
 WHERE id=? AND goal_id=? AND task_id=? AND delivered_run IS NULL
 RETURNING id,kind,COALESCE(source_question,0)`, runID, id, goal, task).
			Scan(&input.ID, &input.Kind, &input.Question)
		if err != nil {
			return "", fmt.Errorf("mark task input delivered: %w", err)
		}
		inputs = append(inputs, input)
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].ID < inputs[j].ID })
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &fields); err != nil {
		return "", fmt.Errorf("decode task request: %w", err)
	}
	if fields == nil {
		return "", fmt.Errorf("task request must be a JSON object")
	}
	raw, err := json.Marshal(inputs)
	if err != nil {
		return "", err
	}
	fields["Inputs"] = raw
	raw, err = json.Marshal(fields)
	return string(raw), err
}
