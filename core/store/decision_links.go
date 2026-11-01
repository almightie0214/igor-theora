package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// DecisionInputError identifies a caller-correctable decision reference or ownership rejection.
type DecisionInputError struct {
	Reason string
}

func (e *DecisionInputError) Error() string { return e.Reason }

func decisionReadError(err error, reason string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return &DecisionInputError{Reason: reason}
	}
	return fmt.Errorf("%s: %w", reason, err)
}

func decisionReferences(ctx context.Context, tx *sql.Tx, d Decision) error {
	if d.SourceInput < 0 || d.SourceDecision < 0 || d.SourceInput != 0 && d.SourceDecision == 0 {
		return &DecisionInputError{Reason: "decision references require positive identities and a source decision"}
	}
	if err := decisionSource(ctx, tx, d.SourceDecision, d.RunID); err != nil {
		return err
	}
	if d.SourceInput == 0 {
		return nil
	}
	var delivered bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r WHERE r.id=i.delivered_run
 AND r.goal_id=i.goal_id AND r.task_id=i.task_id AND r.stage='implement') FROM task_inputs i
 WHERE i.id=? AND i.goal_id=? AND i.task_id=?`, d.SourceInput, d.Goal, d.Task).Scan(&delivered); err != nil {
		return decisionReadError(err, "decision input does not belong to this Task")
	}
	if !delivered {
		return &DecisionInputError{Reason: "decision input has not been delivered"}
	}
	source, err := decisionInputSource(ctx, tx, d.SourceInput)
	if err != nil {
		return err
	}
	if source != d.SourceDecision {
		return &DecisionInputError{Reason: "decision input does not refer to the source decision"}
	}
	return nil
}

// A source decision must already exist on the same Task as the run that names it.
func decisionSource(ctx context.Context, tx *sql.Tx, id, run int64) error {
	if id == 0 {
		return nil
	}
	if id < 0 {
		return &DecisionInputError{Reason: "source decision must be positive"}
	}
	rows, err := decisionRows(ctx, tx, ` AND d.id=?`, id)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return &DecisionInputError{Reason: "source decision does not exist"}
	}
	d := rows[0]
	if err := decisionOwner(ctx, tx, d); err != nil {
		return err
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT goal_id=?2 AND task_id=?3 FROM (`+runTaskSQL("?1")+`)`, run, d.Goal, d.Task).Scan(&same)
	if err != nil {
		return fmt.Errorf("read decision source owner: %w", err)
	}
	if !same {
		return &DecisionInputError{Reason: "source decision belongs to another Task"}
	}
	return nil
}

// The request foreign key identifies the source; the result and Task owner must
// still agree before an input may be attached to a decision.
const decisionInputSourceSQL = `SELECT
 COALESCE(a.decision_id,q.source_decision),c.parent_run,COALESCE(a.decision_id,a.question_id),
 CASE WHEN a.decision_id IS NOT NULL THEN 'decision' ELSE 'question' END,c.id,
 i.goal_id,i.task_id,c.result,c.status
 FROM task_inputs i LEFT JOIN human_questions h ON h.id=i.source_question
 JOIN runs c ON c.id=CASE WHEN i.kind='human_answer' THEN h.advisor_run ELSE i.source_run END
 AND c.stage='advisor' AND c.status IN ('succeeded','failed')
 JOIN advisor_requests a ON a.run_id=c.id
 LEFT JOIN advisor_questions q ON q.id=a.question_id AND q.run_id=c.parent_run
 LEFT JOIN decisions d ON d.id=a.decision_id AND d.run_id=c.parent_run
 WHERE i.id=? AND CASE WHEN i.kind='human_answer' THEN
 q.source_decision IS NOT NULL AND c.status='succeeded'
 AND h.goal_id=i.goal_id AND h.task_id=i.task_id
 AND c.result->>'$.verdict'='human'
 WHEN i.kind IN ('advisor_answer','redirect') THEN i.body=c.result AND (
 d.id IS NOT NULL AND i.source_decision=d.id AND i.source_question IS NULL
 OR i.kind='advisor_answer' AND q.source_decision IS NOT NULL AND i.source_question IS NULL
 AND (i.source_decision IS NULL OR i.source_decision=q.source_decision)
 AND c.status='succeeded' AND c.result->>'$.verdict'='answer')
 ELSE 0 END`

func decisionInputSource(ctx context.Context, tx *sql.Tx, input int64) (int64, error) {
	var decision, parent, source, child int64
	var kind, goal, task, result, status string
	err := tx.QueryRowContext(ctx, decisionInputSourceSQL, input).Scan(&decision, &parent, &source, &kind, &child, &goal, &task, &result, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read decision input source: %w", err)
	}
	var value advisorValue
	if err := json.Unmarshal([]byte(result), &value); err != nil {
		return 0, err
	}
	if err := value.check(source, kind, status); err != nil {
		return 0, &DecisionInputError{Reason: err.Error()}
	}
	owner, err := advisorParent(ctx, tx, parent, source, kind, "")
	if err != nil {
		return 0, err
	}
	if kind == "question" && owner.ParentRun != 0 {
		return 0, &DecisionInputError{Reason: "decision question requires a parent implement run"}
	}
	if err := decisionSource(ctx, tx, decision, child); err != nil {
		return 0, err
	}
	var same bool
	if err := tx.QueryRowContext(ctx, `SELECT goal_id=?2 AND task_id=?3 FROM (`+runTaskSQL("?1")+`)`, child, goal, task).Scan(&same); err != nil {
		return 0, err
	}
	if !same {
		return 0, &DecisionInputError{Reason: "decision input belongs to another Task"}
	}
	return decision, nil
}
