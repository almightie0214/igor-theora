package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

func decisionReferences(ctx context.Context, tx *sql.Tx, d Decision) error {
	if d.SourceInput < 0 || d.SourceDecision < 0 || d.SourceInput != 0 && d.SourceDecision == 0 {
		return fmt.Errorf("decision references require positive identities and a source decision")
	}
	if err := decisionSource(ctx, tx, d.SourceDecision, d.RunID); err != nil {
		return err
	}
	if d.SourceInput == 0 {
		return nil
	}
	var delivered bool
	if err := tx.QueryRowContext(ctx, `SELECT delivered_run IS NOT NULL FROM task_inputs
 WHERE id=? AND goal_id=? AND task_id=?`, d.SourceInput, d.Goal, d.Task).Scan(&delivered); err != nil {
		return fmt.Errorf("read decision input: %w", err)
	}
	if !delivered {
		return fmt.Errorf("decision input has not been delivered")
	}
	source, err := decisionInputSource(ctx, tx, d.SourceInput)
	if err != nil {
		return err
	}
	if source != d.SourceDecision {
		return fmt.Errorf("decision input does not refer to the source decision")
	}
	return nil
}

func decisionSource(ctx context.Context, tx *sql.Tx, seq, run int64) error {
	if seq == 0 {
		return nil
	}
	if seq < 0 {
		return fmt.Errorf("source decision must be positive")
	}
	var source int64
	var kind, payload string
	if err := tx.QueryRowContext(ctx, `SELECT run_id,kind,payload FROM events WHERE seq=?`, seq).Scan(&source, &kind, &payload); err != nil {
		return fmt.Errorf("read source decision: %w", err)
	}
	if kind != "note" {
		return fmt.Errorf("source decision must be a decision note")
	}
	if err := checkAdvisorSource(ctx, tx, source, "decision", payload); err != nil {
		return err
	}
	var note struct {
		Decision Decision `json:"decision"`
	}
	if err := json.Unmarshal([]byte(payload), &note); err != nil {
		return err
	}
	var same bool
	if err := tx.QueryRowContext(ctx, `SELECT a.goal_id=b.goal_id AND a.task_id=b.task_id AND a.goal_id=?3 AND a.task_id=?4
 FROM (`+runTaskSQL("?1")+`) a CROSS JOIN (`+runTaskSQL("?2")+`) b`, source, run, note.Decision.Goal, note.Decision.Task).Scan(&same); err != nil {
		return fmt.Errorf("read decision source owner: %w", err)
	}
	if !same {
		return fmt.Errorf("source decision belongs to another Task")
	}
	return nil
}

// The input's stored link, not a result's numeric request_id alone, selects the
// source kind. Historical questions remain valid after they have been answered.
const decisionInputSourceSQL = `SELECT
 CASE WHEN i.kind='human_answer' THEN source.payload->>'$.source_decision' ELSE i.source_decision END,
 c.parent_run,source.seq,request.payload->>'$.advisor_request.kind',source.payload,c.id,
 i.goal_id,i.task_id
 FROM task_inputs i LEFT JOIN events q ON q.seq=i.source_question
 JOIN runs c ON c.id=CASE WHEN i.kind='human_answer' THEN q.run_id ELSE i.source_run END
 AND c.stage='advisor' AND c.status IN ('succeeded','failed')
 JOIN events request ON request.run_id=c.id AND request.kind='note'
 AND CASE WHEN json_valid(request.payload) THEN json_type(request.payload,'$.advisor_request') END='object'
 JOIN events source ON source.seq=request.payload->>'$.advisor_request.id'
 AND source.run_id=c.parent_run AND source.kind='note'
 AND source.payload=request.payload->>'$.advisor_request.body'
 JOIN events answer ON answer.seq=i.source_event AND answer.kind='note'
 WHERE i.id=? AND CASE WHEN i.kind IN ('advisor_answer','redirect') THEN
 i.source_decision=source.seq AND request.payload->>'$.advisor_request.kind'='decision'
 AND i.body=c.result AND answer.run_id=c.id
 AND CASE WHEN json_valid(answer.payload) THEN answer.payload->>'$.advisor_result' END=json(c.result)
 WHEN i.kind='human_answer' THEN
 request.payload->>'$.advisor_request.kind'='question'
 AND CASE WHEN json_valid(source.payload) THEN json_type(source.payload,'$.source_decision') END='integer'
 AND source.payload->>'$.source_decision'>0 AND q.kind='note'
 AND CASE WHEN json_valid(q.payload) THEN q.payload->>'$.human_question' END=json(c.result)
 AND c.result->>'$.verdict'='human' AND answer.run_id=i.source_run
 AND CASE WHEN json_valid(answer.payload) THEN
 answer.payload->>'$.operator_message.text'=i.body OR
 (answer.payload->>'$.task_chat_answer.text'=i.body AND answer.payload->>'$.task_chat_answer.question'=q.seq) END
 ELSE 0 END`

func decisionInputSource(ctx context.Context, tx *sql.Tx, input int64) (int64, error) {
	var decision, parent, source, child int64
	var kind, payload, goal, task string
	err := tx.QueryRowContext(ctx, decisionInputSourceSQL, input).Scan(&decision, &parent, &source, &kind, &payload, &child, &goal, &task)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read decision input source: %w", err)
	}
	if _, err := advisorParent(ctx, tx, parent, source, kind, payload); err != nil {
		return 0, err
	}
	if err := decisionSource(ctx, tx, decision, child); err != nil {
		return 0, err
	}
	var same bool
	if err := tx.QueryRowContext(ctx, `SELECT goal_id=?2 AND task_id=?3 FROM (`+runTaskSQL("?1")+`)`, child, goal, task).Scan(&same); err != nil {
		return 0, err
	}
	if !same {
		return 0, fmt.Errorf("decision input belongs to another Task")
	}
	return decision, nil
}
