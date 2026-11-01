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

func (s *Store) StartAdvisor(ctx context.Context, parentID, sourceID int64, kind, body string, at time.Time) (out Run, err error) {
	if !map[string]bool{"decision": true, "question": true, "failure": true}[kind] || at.IsZero() {
		return out, fmt.Errorf("advisor requires decision, question or failure and start time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	out, err = startAdvisorTx(ctx, tx, parentID, sourceID, kind, body, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func startAdvisorTx(ctx context.Context, tx *sql.Tx, parentID, sourceID int64, kind, body string, at time.Time) (out Run, err error) {
	parent, err := advisorParent(ctx, tx, parentID, sourceID, kind, body)
	if err != nil {
		return out, err
	}
	if kind == "failure" {
		original, err := attemptAdviceBody(ctx, tx, parent)
		if err != nil {
			return out, err
		}
		if body != original {
			return out, fmt.Errorf("failure body must equal its recorded source")
		}
	}
	out, err = priorAdvisor(ctx, tx, parent.ID, sourceID, kind)
	if err != nil {
		return Run{}, err
	}
	if out.ID != 0 && out.Status != "interrupted" && !(kind == "failure" && out.Status == "failed") {
		return out, nil
	}
	if kind == "failure" {
		if err := currentAttemptAdvice(ctx, tx, parent, body); err != nil {
			return Run{}, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at,parent_run,worktree,base_commit)
	 VALUES(?,?,?,?,'advisor','running',?,?,NULLIF(?,''),NULLIF(?,''))`, LanesGoal, LanesTask, parent.Attempt, parent.Round, timestamp(at), parent.ID, parent.Worktree, parent.BaseCommit)
	if err != nil {
		return Run{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Run{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO advisor_requests(run_id,decision_id,question_id,advice_run) VALUES(?,?,?,?)`, id,
		nullAdvisorSource(kind == "decision", sourceID), nullAdvisorSource(kind == "question", sourceID),
		nullAdvisorSource(kind == "failure", sourceID)); err != nil {
		return Run{}, err
	}
	return scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", id))
}

// The source row names its own run, so a request cannot be paired with another parent.
func advisorParent(ctx context.Context, tx *sql.Tx, parentID, sourceID int64, kind, body string) (Run, error) {
	var sourceRun int64
	var err error
	switch kind {
	case "decision":
		err = tx.QueryRowContext(ctx, `SELECT run_id FROM decisions WHERE id=?`, sourceID).Scan(&sourceRun)
	case "question":
		err = tx.QueryRowContext(ctx, `SELECT run_id FROM advisor_questions WHERE id=?`, sourceID).Scan(&sourceRun)
	case "failure":
		err = tx.QueryRowContext(ctx, `SELECT run_id FROM attempt_advice WHERE run_id=?`, sourceID).Scan(&sourceRun)
	default:
		return Run{}, &DecisionInputError{Reason: "advisor kind must be decision, question or failure"}
	}
	if err != nil {
		return Run{}, decisionReadError(err, "advisor source does not exist")
	}
	if sourceRun != parentID {
		return Run{}, &DecisionInputError{Reason: "advisor source belongs to another run"}
	}
	parent, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", parentID))
	if err != nil {
		return Run{}, err
	}
	if kind != "failure" && parent.Stage != "implement" {
		return Run{}, fmt.Errorf("advisor source must belong to an implement run")
	}
	if kind == "failure" {
		if err := checkFailureSource(ctx, tx, parentID, body); err != nil {
			return Run{}, err
		}
	}
	return parent, nil
}

const advisorPriorSQL = "SELECT " + runColumns + ` FROM runs r JOIN advisor_requests a ON a.run_id=r.id
 WHERE r.parent_run=? AND r.stage='advisor'
 AND CASE ?2 WHEN 'decision' THEN a.decision_id WHEN 'question' THEN a.question_id ELSE a.advice_run END=?3
 AND (?2<>'failure' OR r.id>COALESCE((SELECT q.advisor_run FROM attempt_advice advice
 JOIN task_inputs i ON i.id=advice.answer_input JOIN human_questions q ON q.id=i.source_question WHERE advice.run_id=?3),0)
 AND NOT EXISTS(SELECT 1 FROM decisions d JOIN attempt_advice advice ON advice.run_id=?3
 WHERE d.run_id=r.id AND d.situation->>'$.command_generation'<>advice.command_generation))
 ORDER BY r.id DESC LIMIT 1`

// A repeated request for the same source reuses the earlier child.
func priorAdvisor(ctx context.Context, tx *sql.Tx, parentID, sourceID int64, kind string) (Run, error) {
	out, err := scanRun(tx.QueryRowContext(ctx, advisorPriorSQL, parentID, kind, sourceID))
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, ErrRunNotFound) {
		return Run{}, err
	}
	return Run{}, nil
}

func (s *Store) FinishAdvisor(ctx context.Context, id int64, status string, fail graph.Failure, result string, at time.Time) error {
	return s.endAdvisor(ctx, id, status, fail, result, at, false)
}

// FailAdvisor closes an abandoned execution without replacing a committed choice.
func (s *Store) FailAdvisor(ctx context.Context, id int64, fail graph.Failure, result string, at time.Time) error {
	status := "failed"
	if fail == graph.Interrupted {
		status = "interrupted"
	}
	return s.endAdvisor(ctx, id, status, fail, result, at, true)
}

func (s *Store) endAdvisor(ctx context.Context, id int64, status string, fail graph.Failure, result string, at time.Time, onlyRunning bool) (err error) {
	if err = checkRunFinish(status, fail); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", id))
	if err != nil {
		return err
	}
	if onlyRunning && run.Stage == "advisor" && run.Status != "running" {
		return nil
	}
	if err = finishAdvisor(ctx, tx, run, status, fail, result, at); err != nil {
		return err
	}
	return tx.Commit()
}

func finishAdvisor(ctx context.Context, tx *sql.Tx, run Run, status string, fail graph.Failure, result string, at time.Time) error {
	if run.Stage != "advisor" || run.ParentRun == 0 {
		return fmt.Errorf("finish advisor requires an advisor child")
	}
	if run.Status != "running" && (run.Status != status || run.Failure != fail || run.Result != result) {
		return fmt.Errorf("advisor result already finalized with different content")
	}
	if run.Status == "running" {
		var value advisorValue
		if status == "succeeded" {
			if err := json.Unmarshal([]byte(result), &value); err != nil {
				return err
			}
		}
		if value.Verdict == "human" && value.Category != "" {
			if err := taskAdvisorExecution(ctx, tx, run); err != nil {
				return err
			}
		}
		if err := finishRun(ctx, tx, run.ID, status, fail, result, at); err != nil {
			return err
		}
		run.Status, run.Result, run.FinishedAt = status, result, at
	}
	if run.Status != "interrupted" {
		return linkAdvisorResult(ctx, tx, run)
	}
	return nil
}

// A request row names its source kind and identity; reading it is the whole link.
func advisorRequest(ctx context.Context, tx *sql.Tx, runID int64) (id int64, kind string, err error) {
	var decision, question, advice int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(decision_id,0),COALESCE(question_id,0),COALESCE(advice_run,0)
 FROM advisor_requests WHERE run_id=?`, runID).Scan(&decision, &question, &advice)
	if err != nil {
		return 0, "", fmt.Errorf("read advisor request: %w", err)
	}
	switch {
	case decision != 0:
		return decision, "decision", nil
	case question != 0:
		return question, "question", nil
	default:
		return advice, "failure", nil
	}
}

func linkAdvisorResult(ctx context.Context, tx *sql.Tx, run Run) error {
	source, kind, err := advisorRequest(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	body := ""
	if kind == "failure" {
		body, err = attemptChoiceBody(ctx, tx, run)
		if err != nil {
			return err
		}
	}
	parent, err := advisorParent(ctx, tx, run.ParentRun, source, kind, body)
	if err != nil {
		return err
	}
	var value advisorValue
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		return fmt.Errorf("decode advisor result: %w", err)
	}
	if err := value.check(source, kind, run.Status); err != nil {
		return err
	}
	if kind == "failure" {
		if err := recordAttemptChoice(ctx, tx, run, body, value); err != nil {
			return err
		}
	}
	if run.Status == "succeeded" && value.Verdict == "human" {
		return linkHumanQuestion(ctx, tx, run, value)
	}
	if kind == "failure" || run.Status == "succeeded" && value.Verdict == "ok" {
		return nil
	}
	inputKind := "advisor_answer"
	if value.Verdict == "redirect" {
		inputKind = "redirect"
	}
	_, err = tx.ExecContext(ctx, advisorInputSQL(), parent.ID, inputKind, run.Result, timestamp(run.FinishedAt),
		nullAdvisorSource(kind == "decision", source), nil, run.ID)
	return err
}

func advisorInputSQL() string {
	return `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_decision,source_question,source_run)
 SELECT goal_id,task_id,?2,?3,?4,?5,?6,?7 FROM (` + runTaskSQL("?1") + `) WHERE 1
 ON CONFLICT(source_run) WHERE kind IN ('advisor_answer','redirect') DO NOTHING`
}

func nullAdvisorSource(use bool, id int64) any {
	if use {
		return id
	}
	return nil
}

type advisorValue struct {
	RequestID      int64           `json:"request_id"`
	Verdict        string          `json:"verdict"`
	Summary        string          `json:"summary"`
	Instruction    string          `json:"instruction"`
	Reason         string          `json:"reason"`
	Category       string          `json:"category"`
	Need           string          `json:"need"`
	Recommendation string          `json:"recommendation"`
	Error          string          `json:"error"`
	CallID         string          `json:"call_id,omitempty"`
	Split          json.RawMessage `json:"split,omitempty"`
}

func (value advisorValue) check(request int64, kind, status string) error {
	if value.RequestID != request {
		return fmt.Errorf("advisor result request does not match source")
	}
	if status != "succeeded" {
		if strings.TrimSpace(value.Error) == "" {
			return fmt.Errorf("failed advisor requires an error result")
		}
		return nil
	}
	if kind == "failure" {
		return value.checkAttemptChoice()
	}
	valid := false
	switch kind + "/" + value.Verdict {
	case "decision/ok":
		valid = true
	case "decision/redirect":
		valid = strings.TrimSpace(value.Instruction) != ""
	case "question/answer", "question/human":
		valid = strings.TrimSpace(value.Summary) != "" && strings.TrimSpace(value.Instruction) != ""
		if value.Verdict == "human" && value.Category != "" {
			return value.checkTaskQuestion()
		}
	}
	if value.Verdict == "human" && strings.TrimSpace(value.Reason) == "" {
		valid = false
	}
	if !valid {
		return fmt.Errorf("invalid advisor verdict for request kind")
	}
	return nil
}

func taskAdvisorExecution(ctx context.Context, tx *sql.Tx, run Run) error {
	source, kind, err := advisorRequest(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	if kind != "failure" {
		return taskQuestionExecution(ctx, tx, run.ParentRun)
	}
	parentRun, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", run.ParentRun))
	if err != nil {
		return err
	}
	body, err := attemptAdviceBody(ctx, tx, parentRun)
	if err != nil {
		return err
	}
	parent, err := advisorParent(ctx, tx, run.ParentRun, source, kind, body)
	if err != nil {
		return err
	}
	if err := currentAttemptAdvice(ctx, tx, parent, body); err != nil {
		return err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT t.status='running' AND t.execution_selected=1 FROM tasks t
 WHERE t.goal_id=? AND t.id=?`, parent.GoalID, parent.TaskID).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("failure question requires its active Task execution")
	}
	return nil
}
