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
	Display     string
	At          time.Time
}

const humanTaskSQL = `SELECT ?1 AS goal_id,?2 AS task_id`

// Attempt numbers repeat after retry; only root execution boundaries retire
// questions. Descendants stay tied to their root even if they finish later.
func humanExecutionSQL(task string) string {
	return scopedRunsSQL("r.id,r.parent_run,r.attempt,r.stage,r.status", task) + `, execution_runs AS (
 SELECT a.* FROM attributed_runs a JOIN tasks t
 ON t.goal_id=a.goal_id AND t.id=a.task_id AND t.attempt=a.attempt
 WHERE a.parent_run IS NULL
 AND a.id>COALESCE((SELECT MAX(r.id) FROM runs r CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE r.goal_id=a.goal_id AND r.task_id=a.task_id
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.operator_action.action' END IN ('retry','reopen')),0)
 AND NOT EXISTS(SELECT 1 FROM runs p WHERE p.goal_id=a.goal_id AND p.task_id=a.task_id
 AND p.attempt=a.attempt AND p.stage='prepare' AND p.id>a.id
 AND EXISTS(SELECT 1 FROM runs prior WHERE prior.goal_id=p.goal_id AND prior.task_id=p.task_id
 AND prior.attempt=p.attempt AND prior.id<p.id AND prior.stage<>'grade' AND prior.status<>'interrupted'
 AND NOT EXISTS(SELECT 1 FROM runs between_run WHERE between_run.goal_id=p.goal_id AND between_run.task_id=p.task_id
 AND between_run.attempt=p.attempt AND between_run.stage='prepare' AND between_run.id>prior.id AND between_run.id<p.id)))
 UNION ALL
 SELECT child.* FROM attributed_runs child JOIN execution_runs parent ON child.parent_run=parent.id
 ) `
}

func humanQuestionsSQL(task string) string {
	return humanExecutionSQL(task) + `, human_questions AS (
 SELECT q.seq,q.run_id,q.payload,q.at,child.goal_id,child.task_id,child.attempt
 FROM execution_runs child CROSS JOIN events q ON q.run_id=child.id AND q.kind='note'
 WHERE (child.stage='advisor' OR ` + storedQuestionSQL + `)
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.human_question') END='object'
 AND NOT EXISTS(SELECT 1 FROM task_inputs i WHERE i.goal_id=child.goal_id AND i.task_id=child.task_id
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
	rows, err := s.db.QueryContext(ctx, humanQuestionsListSQL, ref.GoalID, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("query human questions: %w", err)
	}
	defer rows.Close()
	var out []HumanQuestion
	for rows.Next() {
		var question HumanQuestion
		var at string
		if err := rows.Scan(&question.Seq, &question.RunID, &question.Summary, &question.Instruction, &question.Reason, &question.Display, &at); err != nil {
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

var humanQuestionsListSQL = humanQuestionsSQL(humanTaskSQL) + `SELECT seq,run_id,
 COALESCE(NULLIF(payload->>'$.human_question.need',''),payload->>'$.human_question.summary',''),COALESCE(NULLIF(payload->>'$.human_question.recommendation',''),payload->>'$.human_question.instruction',''),
 COALESCE(payload->>'$.human_question.reason',''),COALESCE((SELECT d.answer FROM design_turns d WHERE d.task_question_seq=human_questions.seq),payload->>'$.human_question.display',''),at
 FROM human_questions ORDER BY seq`
