package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

const answerReadTasksSQL = `SELECT DISTINCT goal_id,task_id FROM task_inputs WHERE kind='human_answer' AND source_turn IS NOT NULL`

const deliveredAnswersSQL = `SELECT id,delivered_run,created_at FROM task_inputs
 WHERE kind='human_answer' AND source_turn IS NOT NULL AND delivered_run IS NOT NULL
 ORDER BY id`

func answerReadsSQL() string {
	return scopedRunsSQL("r.id", answerReadTasksSQL) + `, answer_reads AS MATERIALIZED (
 SELECT a.goal_id,a.task_id,a.id AS run_id,
  json_extract(e.payload,'$.goal_chat_read.input') AS input_id,e.at AS read_at
 FROM attributed_runs a
 CROSS JOIN events e ON e.run_id=a.id AND e.kind='tool_result'
 WHERE json_valid(e.payload)
  AND json_type(e.payload,'$.goal_chat_read')='object'
  AND json_type(e.payload,'$.goal_chat_read.input')='integer'
)`
}

func readAnswersSQL() string {
	return answerReadsSQL() + `
 SELECT DISTINCT i.id,i.created_at,ar.run_id
 FROM task_inputs i
 JOIN answer_reads ar ON ar.goal_id=i.goal_id AND ar.task_id=i.task_id AND ar.input_id=i.id
 WHERE i.kind='human_answer' AND i.source_turn IS NOT NULL AND i.delivered_run IS NOT NULL
 ORDER BY i.id,ar.run_id`
}

func citedUnreadAnswersSQL() string {
	return answerReadsSQL() + `
 SELECT d.id,d.run_id,d.at,COALESCE(ar.read_at,'')
 FROM decisions d
 JOIN task_inputs i ON i.id=d.source_input
 LEFT JOIN answer_reads ar ON ar.goal_id=d.goal_id AND ar.task_id=d.task_id
  AND ar.goal_id=i.goal_id AND ar.task_id=i.task_id AND ar.input_id=i.id
 WHERE i.kind='human_answer' AND i.source_turn IS NOT NULL
 ORDER BY d.id`
}

func (m Metrics) readAnswerReads(ctx context.Context, tx *sql.Tx) error {
	for _, name := range []string{"human_answers.delivered", "human_answers.read", "human_answers.cited_unread"} {
		m.put(name, 0)
	}
	if err := m.readDeliveredAnswers(ctx, tx); err != nil {
		return err
	}
	if err := m.readReadAnswers(ctx, tx); err != nil {
		return err
	}
	return m.readCitedUnreadAnswers(ctx, tx)
}

func (m Metrics) readDeliveredAnswers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, deliveredAnswersSQL)
	if err != nil {
		return fmt.Errorf("query retro delivered answers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, runID int64
		var at string
		if err := rows.Scan(&id, &runID, &at); err != nil {
			return fmt.Errorf("read retro delivered answer: %w", err)
		}
		created, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("retro delivered answer %d time: %w", id, err)
		}
		if m.contains(created) {
			m.add("human_answers.delivered", 1, runID)
		}
	}
	return rows.Err()
}

func (m Metrics) readReadAnswers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, readAnswersSQL())
	if err != nil {
		return fmt.Errorf("query retro read answers: %w", err)
	}
	defer rows.Close()
	seen := make(map[int64]bool)
	for rows.Next() {
		var id, runID int64
		var at string
		if err := rows.Scan(&id, &at, &runID); err != nil {
			return fmt.Errorf("read retro read answer: %w", err)
		}
		created, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("retro read answer %d time: %w", id, err)
		}
		if !m.contains(created) {
			continue
		}
		if !seen[id] {
			seen[id] = true
			m.add("human_answers.read", 1, runID)
			continue
		}
		m.add("human_answers.read", 0, runID)
	}
	return rows.Err()
}

type citedAnswerDecision struct {
	run  int64
	read bool
}

func (m Metrics) readCitedUnreadAnswers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, citedUnreadAnswersSQL())
	if err != nil {
		return fmt.Errorf("query retro cited answers: %w", err)
	}
	defer rows.Close()
	var order []int64
	decisions := make(map[int64]*citedAnswerDecision)
	for rows.Next() {
		var id, runID int64
		var at, readAt string
		if err := rows.Scan(&id, &runID, &at, &readAt); err != nil {
			return fmt.Errorf("read retro cited answer: %w", err)
		}
		decided, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("retro cited decision %d time: %w", id, err)
		}
		if !m.contains(decided) {
			continue
		}
		entry := decisions[id]
		if entry == nil {
			entry = &citedAnswerDecision{run: runID}
			decisions[id] = entry
			order = append(order, id)
		}
		if readAt == "" {
			continue
		}
		readTime, err := time.Parse(time.RFC3339, readAt)
		if err != nil {
			return fmt.Errorf("retro answer read time for decision %d: %w", id, err)
		}
		if !readTime.After(decided) {
			entry.read = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range order {
		if !decisions[id].read {
			m.add("human_answers.cited_unread", 1, decisions[id].run)
		}
	}
	return nil
}
