package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

func (m Metrics) readQuestions(ctx context.Context, tx *sql.Tx) error {
	for _, name := range []string{"escalations", "escalations@login", "escalations@account", "escalations@outcome"} {
		m.put(name, 0)
	}
	// Historical acceptances include answered and retired questions, independently of their display.
	rows, err := tx.QueryContext(ctx, `SELECT e.run_id,e.at,e.payload->>'$.human_question.category'
	 FROM events e JOIN runs r ON r.id=e.run_id
	 WHERE e.kind='note' AND r.stage='advisor' AND r.status='succeeded' AND r.parent_run IS NOT NULL
	 AND CASE WHEN json_valid(e.payload) THEN
	 json_type(e.payload,'$.human_question')='object' AND e.payload->>'$.human_question.verdict'='human'
	 AND e.payload->>'$.human_question.category' IN ('login','account','outcome') ELSE 0 END`)
	if err != nil {
		return fmt.Errorf("query retro questions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var at, category string
		if err := rows.Scan(&id, &at, &category); err != nil {
			return fmt.Errorf("read retro question: %w", err)
		}
		accepted, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("retro question time: %w", err)
		}
		if m.contains(accepted) {
			m.add("escalations", 1, id)
			m.add("escalations@"+category, 1, id)
		}
	}
	return rows.Err()
}
