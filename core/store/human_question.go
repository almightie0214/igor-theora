package store

import (
	"context"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type HumanQuestion struct {
	Seq         int64
	RunID       int64
	Summary     string
	Instruction string
	Reason      string
	At          time.Time
}

func humanQuestionsSQL() string {
	return attributedRunsSQL("r.id,r.attempt,r.stage") + `, human_questions AS (
 SELECT q.seq,q.run_id,q.payload,q.at,t.goal_id,t.id AS task_id,t.attempt
 FROM events q JOIN attributed_runs child ON child.id=q.run_id AND child.stage='advisor'
 JOIN tasks t ON t.goal_id=child.goal_id AND t.id=child.task_id AND t.attempt=child.attempt
 WHERE q.kind='note'
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.human_question') END='object'
 AND NOT EXISTS(SELECT 1 FROM task_inputs i WHERE i.goal_id=t.goal_id AND i.task_id=t.id
 AND i.kind='human_answer' AND i.source_question=q.seq)
 ) `
}

func (s *Store) HumanQuestions(ctx context.Context, ref graph.TaskRef) ([]HumanQuestion, error) {
	if ref.GoalID == "" || ref.ID == "" {
		return nil, fmt.Errorf("human questions require a single task")
	}
	active, err := s.TaskInputsActive(ctx)
	if err != nil || !active {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, humanQuestionsSQL()+`SELECT seq,run_id,
 COALESCE(payload->>'$.human_question.summary',''),COALESCE(payload->>'$.human_question.instruction',''),
 COALESCE(payload->>'$.human_question.reason',''),at
 FROM human_questions WHERE goal_id=? AND task_id=? ORDER BY seq`, ref.GoalID, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("query human questions: %w", err)
	}
	defer rows.Close()
	var out []HumanQuestion
	for rows.Next() {
		var question HumanQuestion
		var at string
		if err := rows.Scan(&question.Seq, &question.RunID, &question.Summary, &question.Instruction, &question.Reason, &at); err != nil {
			return nil, fmt.Errorf("read human question: %w", err)
		}
		question.At, err = time.Parse(time.RFC3339, at)
		if err != nil {
			return nil, fmt.Errorf("read human question time: %w", err)
		}
		out = append(out, question)
	}
	return out, rows.Err()
}
