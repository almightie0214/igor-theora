package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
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
const humanGoalTasksSQL = `SELECT goal_id,id AS task_id FROM tasks task WHERE goal_id=?1 AND ` + taskUnfinishedSQL

// Attempt numbers repeat after a reopen; only root execution boundaries retire
// questions. Descendants stay tied to their root even if they finish later.
// A question stays open until its own Task has a human answer for it.
func humanExecutionSQL(task string) string {
	return scopedRunsSQL("r.id,r.parent_run,r.attempt,r.stage,r.status", task) + `, reopen_bounds AS MATERIALIZED (
 SELECT t.goal_id,t.task_id,MAX(r.id) AS max_id
 FROM target_task t CROSS JOIN runs r ON r.goal_id=t.goal_id AND r.task_id=t.task_id
 CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE CASE WHEN json_valid(e.payload) THEN e.payload->>'$.operator_action.action' END = 'reopen'
 GROUP BY t.goal_id,t.task_id
), execution_runs AS (
 SELECT a.* FROM attributed_runs a JOIN tasks t
 ON t.goal_id=a.goal_id AND t.id=a.task_id AND t.attempt=a.attempt
 LEFT JOIN reopen_bounds rb ON rb.goal_id=a.goal_id AND rb.task_id=a.task_id
 WHERE a.parent_run IS NULL
 AND a.id>COALESCE(rb.max_id,0)
 AND NOT EXISTS(SELECT 1 FROM runs p WHERE p.goal_id=a.goal_id AND p.task_id=a.task_id
 AND p.attempt=a.attempt AND p.stage='prepare' AND p.id>a.id
 AND EXISTS(SELECT 1 FROM runs prior WHERE prior.goal_id=p.goal_id AND prior.task_id=p.task_id
 AND prior.attempt=p.attempt AND prior.id<p.id AND prior.stage<>'grade' AND prior.status<>'interrupted'
 AND NOT EXISTS(SELECT 1 FROM runs between_run WHERE between_run.goal_id=p.goal_id AND between_run.task_id=p.task_id
 AND between_run.attempt=p.attempt AND between_run.stage='prepare' AND between_run.id>prior.id AND between_run.id<p.id)))
 UNION ALL
 SELECT parent.goal_id,parent.task_id,child.id,child.parent_run,child.attempt,child.stage,child.status
 FROM execution_runs parent CROSS JOIN runs child ON child.parent_run=parent.id
 ) `
}

func humanQuestionsSQL(task string) string {
	return humanExecutionSQL(task) + `, task_questions AS (
 SELECT h.id,h.advisor_run
 FROM execution_runs child CROSS JOIN human_questions h ON h.advisor_run=child.id WHERE child.stage='advisor'
 AND NOT EXISTS(SELECT 1 FROM task_inputs i WHERE i.goal_id=h.goal_id AND i.task_id=h.task_id
 AND i.kind='human_answer' AND i.source_question=h.id)
) `
}

const humanQuestionPostedDisplaySQL = `(SELECT d.answer FROM design_turns d WHERE d.task_question_seq=q.id)`
const humanQuestionResultDisplaySQL = `(SELECT json_extract(r.result,'$.display') FROM runs r WHERE r.id=q.advisor_run)`
const humanQuestionColumns = `q.id,q.advisor_run,h.summary,h.instruction,h.reason,
 COALESCE(` + humanQuestionPostedDisplaySQL + `,` + humanQuestionResultDisplaySQL + `,''),h.at`

var humanQuestionsListSQL = humanQuestionsSQL(humanTaskSQL) + `SELECT ` + humanQuestionColumns + `
 FROM task_questions q JOIN human_questions h ON h.id=q.id ORDER BY q.id`

func (s *Store) HumanQuestions(ctx context.Context, ref graph.TaskRef) ([]HumanQuestion, error) {
	if ref.GoalID == "" || ref.ID == "" {
		return nil, fmt.Errorf("human questions require a single task")
	}
	rows, err := s.db.QueryContext(ctx, humanQuestionsListSQL, ref.GoalID, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("query human questions: %w", err)
	}
	defer rows.Close()
	var out []HumanQuestion
	for rows.Next() {
		var q HumanQuestion
		var at string
		if err := rows.Scan(&q.Seq, &q.RunID, &q.Summary, &q.Instruction, &q.Reason, &q.Display, &at); err != nil {
			return nil, err
		}
		q.At, err = time.Parse(time.RFC3339, at)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (s *Store) GoalHasOpenQuestions(ctx context.Context, goal string) (bool, error) {
	var open bool
	err := s.db.QueryRowContext(ctx, humanQuestionsSQL(humanGoalTasksSQL)+`SELECT EXISTS(SELECT 1`+openTaskQuestionRows+` AND h.goal_id=?1)`, goal).Scan(&open)
	return open, err
}

type GoalQuestion struct {
	TaskID  string
	Seq     int64
	Display string
}

// Advisor results can be committed even when settings prevent posting a turn.
var goalOpenQuestionsSQL = humanQuestionsSQL(humanGoalTasksSQL) + `SELECT h.task_id,q.id,COALESCE(` +
	humanQuestionPostedDisplaySQL + `,NULLIF(` + humanQuestionResultDisplaySQL + `,''),
 h.summary||char(10)||h.reason||char(10)||h.instruction)` + openTaskQuestionRows + ` AND h.goal_id=?1 ORDER BY q.id`

// GoalOpenQuestions reads current unanswered questions of unfinished Tasks in seq order.
func (s *Store) GoalOpenQuestions(ctx context.Context, goal string) ([]GoalQuestion, error) {
	rows, err := s.db.QueryContext(ctx, goalOpenQuestionsSQL, goal)
	if err != nil {
		return nil, fmt.Errorf("query open questions for Goal %s: %w", goal, err)
	}
	defer rows.Close()
	var out []GoalQuestion
	for rows.Next() {
		var q GoalQuestion
		if err := rows.Scan(&q.TaskID, &q.Seq, &q.Display); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

var humanQuestionsByTaskSQL = humanQuestionsSQL(`SELECT goal_id,id AS task_id FROM tasks`) + `SELECT h.goal_id,h.task_id,` + humanQuestionColumns + `
 FROM task_questions q JOIN human_questions h ON h.id=q.id ORDER BY q.id`

// HumanQuestionsByTask reads every Task's open questions once, so a board snapshot
// does not repeat the execution scope query for each Task.
func (s *Store) HumanQuestionsByTask(ctx context.Context) (map[string][]HumanQuestion, error) {
	rows, err := s.db.QueryContext(ctx, humanQuestionsByTaskSQL)
	if err != nil {
		return nil, fmt.Errorf("query human questions: %w", err)
	}
	defer rows.Close()
	out := map[string][]HumanQuestion{}
	for rows.Next() {
		var question HumanQuestion
		var ref graph.TaskRef
		var at string
		if err := rows.Scan(&ref.GoalID, &ref.ID, &question.Seq, &question.RunID, &question.Summary, &question.Instruction, &question.Reason, &question.Display, &at); err != nil {
			return nil, fmt.Errorf("read human question: %w", err)
		}
		if question.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read human question time: %w", err)
		}
		key := ref.GoalID + "/" + ref.ID
		out[key] = append(out[key], question)
	}
	return out, rows.Err()
}

func humanQuestionQuery() string {
	return humanQuestionsSQL(runTaskSQL("?1")) + `SELECT q.id FROM runs r CROSS JOIN task_questions q
 WHERE r.id=?1 AND r.id IN (SELECT id FROM execution_runs)
 AND r.stage='implement' AND NOT EXISTS(SELECT 1 FROM attempt_advice advice WHERE advice.run_id=r.id) ORDER BY q.id LIMIT 1`
}

func (s *Store) HasHumanQuestion(ctx context.Context, runID int64) (bool, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, humanQuestionQuery(), runID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return id != 0, err
}

func linkHumanQuestion(ctx context.Context, tx *sql.Tx, run Run, value advisorValue) error {
	var goal, task string
	if err := tx.QueryRowContext(ctx, runTaskSQL("?"), run.ParentRun).Scan(&goal, &task); err != nil {
		return err
	}
	summary, instruction := value.Need, value.Recommendation
	if strings.TrimSpace(summary) == "" {
		summary = value.Summary
	}
	if strings.TrimSpace(instruction) == "" {
		instruction = value.Instruction
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO human_questions(advisor_run,goal_id,task_id,summary,instruction,reason,category,at)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(advisor_run) DO NOTHING`,
		run.ID, goal, task, summary, instruction, value.Reason, value.Category, timestamp(run.FinishedAt))
	return err
}
