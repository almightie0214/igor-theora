package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type AttemptAdvice struct {
	SourceRun         int64     `json:"source_run"`
	Goal              string    `json:"goal"`
	Task              string    `json:"task"`
	Attempt           int       `json:"attempt"`
	DefinitionHash    string    `json:"definition_hash"`
	CommandGeneration int64     `json:"command_generation"`
	AnswerInput       int64     `json:"answer_input,omitempty"`
	At                time.Time `json:"at"`
}

// RecordAttemptAdvice pins the failed source, not a preceding successful run.
// The execution owner excludes valid same-attempt continuations before calling.
func (s *Store) RecordAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID int64, at time.Time) (out AttemptAdvice, err error) {
	if ref.GoalID == "" || ref.ID == "" || sourceID <= 0 || at.IsZero() {
		return out, fmt.Errorf("attempt advice requires task, source and time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	out, err = recordAttemptAdvice(ctx, tx, ref, sourceID, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func recordAttemptAdvice(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, sourceID int64, at time.Time) (out AttemptAdvice, err error) {
	run, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, run)
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out, err = attemptAdviceIdentity(ctx, tx, run)
	if err != nil {
		return out, err
	}
	out.At = at.UTC().Truncate(time.Second)
	_, err = tx.ExecContext(ctx, `INSERT INTO attempt_advice(run_id,definition_hash,command_generation,at) VALUES(?,?,?,?)`, sourceID, out.DefinitionHash, out.CommandGeneration, timestamp(at))
	return out, err
}

func readAttemptAdvice(ctx context.Context, tx *sql.Tx, run Run) (out AttemptAdvice, err error) {
	out.SourceRun, out.Goal, out.Task, out.Attempt = run.ID, run.GoalID, run.TaskID, run.Attempt
	var at string
	err = tx.QueryRowContext(ctx, `SELECT definition_hash,command_generation,COALESCE(answer_input,0),at FROM attempt_advice WHERE run_id=?`, run.ID).Scan(&out.DefinitionHash, &out.CommandGeneration, &out.AnswerInput, &at)
	if err != nil {
		return out, err
	}
	out.At, err = time.Parse(time.RFC3339, at)
	if err == nil && out.DefinitionHash == "" {
		err = fmt.Errorf("failure source identity does not match its execution")
	}
	return out, err
}

func attemptAdviceBody(ctx context.Context, tx *sql.Tx, run Run) (string, error) {
	advice, err := readAttemptAdvice(ctx, tx, run)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(advice)
	return string(data), err
}

// A committed decision owns its submitted snapshot after the advice row advances.
func attemptChoiceBody(ctx context.Context, tx *sql.Tx, run Run) (string, error) {
	var body string
	err := tx.QueryRowContext(ctx, `SELECT situation FROM decisions WHERE run_id=?`, run.ID).Scan(&body)
	if !errors.Is(err, sql.ErrNoRows) {
		return body, err
	}
	parent, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", run.ParentRun))
	if err != nil {
		return "", err
	}
	return attemptAdviceBody(ctx, tx, parent)
}

func attemptAdviceSource(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, sourceID int64) (Run, error) {
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=? AND goal_id=? AND task_id=? AND goal_id NOT IN "+reservedGoals, sourceID, ref.GoalID, ref.ID))
	if err != nil {
		return run, err
	}
	if !AttemptExecutionRoot(run) || run.Attempt <= 0 || run.Round <= 0 || run.Status != "failed" || run.FinishedAt.IsZero() {
		return run, fmt.Errorf("attempt advice requires a terminal failed Task execution root")
	}
	var result struct {
		Budget             string `json:"budget"`
		PublicationUnknown bool   `json:"publication_unknown"`
	}
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			return run, fmt.Errorf("decode failed source result: %w", err)
		}
	}
	if result.PublicationUnknown || !graph.ConsumesAttempt(run.Failure, run.Stage == "implement" && result.Budget == "limit") {
		return run, fmt.Errorf("attempt advice requires a consuming failure")
	}
	return run, nil
}

// Auxiliary roots can refer to the Task but do not own its attempt result.
func AttemptExecutionRoot(run Run) bool {
	if run.ParentRun != 0 || run.Stage == "gate" && filepath.Base(run.Worktree) == "integration" {
		return false
	}
	switch run.Stage {
	case "maestro", "grade", "goal_review", "release", "brief", "watch", "land", "curate", "design", "retro", "design_review", "check", "wiki", "advisor":
		return false
	}
	return true
}

func attemptAdviceIdentity(ctx context.Context, tx *sql.Tx, run Run) (AttemptAdvice, error) {
	identity := AttemptAdvice{SourceRun: run.ID, Goal: run.GoalID, Task: run.TaskID, Attempt: run.Attempt}
	var definition string
	err := tx.QueryRowContext(ctx, humanExecutionSQL(runTaskSQL("?1"))+`SELECT t.command_generation,
 json_array(g.title,g.spec,g.design,t.title,t.spec,t.touches,t.allowed,t.checks,t.brief,t.compare,t.reverts,t.switch_on_merge,
 (SELECT json_group_array(json_array(from_goal,from_task)) FROM (SELECT from_goal,from_task FROM task_edges WHERE goal_id=t.goal_id AND to_task=t.id ORDER BY from_goal,from_task)))
 FROM execution_runs r JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id JOIN goals g ON g.id=t.goal_id
 WHERE r.id=?1 AND t.status IN ('running','paused','ready','blocked')
 AND NOT (t.status='blocked' AND substr(COALESCE(t.blocked_reason,''),1,8)='closed: ')`, run.ID).Scan(&identity.CommandGeneration, &definition)
	if err != nil {
		return identity, fmt.Errorf("read current failure execution: %w", err)
	}
	identity.DefinitionHash = fmt.Sprintf("%x", sha256.Sum256([]byte(definition)))
	return identity, nil
}

func checkFailureSource(ctx context.Context, tx *sql.Tx, parentID int64, payload string) error {
	parent, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", parentID))
	if err != nil {
		return err
	}
	source, err := attemptAdviceSource(ctx, tx, graph.TaskRef{GoalID: parent.GoalID, ID: parent.TaskID}, parentID)
	if err != nil {
		return err
	}
	if err := checkAttemptAdvice(source, payload); err != nil {
		return err
	}
	return checkAttemptAnswer(ctx, tx, source, payload)
}

func checkAttemptAdvice(run Run, payload string) error {
	var identity AttemptAdvice
	if err := json.Unmarshal([]byte(payload), &identity); err != nil {
		return err
	}
	if identity.SourceRun != run.ID || identity.Goal != run.GoalID || identity.Task != run.TaskID || identity.Attempt != run.Attempt || identity.DefinitionHash == "" || identity.CommandGeneration < 0 {
		return fmt.Errorf("failure source identity does not match its execution")
	}
	return nil
}

func currentAttemptAdvice(ctx context.Context, tx *sql.Tx, run Run, payload string) error {
	identity, err := attemptAdviceIdentity(ctx, tx, run)
	if err != nil {
		return err
	}
	var advice AttemptAdvice
	if err := json.Unmarshal([]byte(payload), &advice); err != nil {
		return err
	}
	if advice.DefinitionHash != identity.DefinitionHash || advice.CommandGeneration != identity.CommandGeneration {
		if advice.CommandGeneration != identity.CommandGeneration {
			var stopped bool
			if err := tx.QueryRowContext(ctx, `SELECT execution_selected=0 AND status='running' AND attempt=? FROM tasks WHERE goal_id=? AND id=?`, run.Attempt, run.GoalID, run.TaskID).Scan(&stopped); err != nil {
				return err
			}
			if stopped {
				return ErrTaskInputStopped
			}
		}
		return fmt.Errorf("failure source definition or execution generation changed")
	}
	return nil
}

func recordAttemptChoice(ctx context.Context, tx *sql.Tx, run Run, body string, value advisorValue) error {
	if run.Status != "succeeded" {
		return nil
	}
	if strings.TrimSpace(value.CallID) == "" {
		return fmt.Errorf("failure choice requires its submit_advice call_id")
	}
	var advice AttemptAdvice
	if err := json.Unmarshal([]byte(body), &advice); err != nil {
		return err
	}
	_, err := recordDecision(ctx, tx, Decision{RunID: run.ID, CallID: value.CallID, Goal: advice.Goal, Task: advice.Task,
		Attempt: run.Attempt, Round: run.Round, Situation: body, Choice: run.Result, Reason: value.Reason}, run.FinishedAt)
	return err
}

func attemptDecisionOwner(ctx context.Context, tx *sql.Tx, d Decision) error {
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", d.RunID))
	if err != nil {
		return err
	}
	var request int64
	if err := tx.QueryRowContext(ctx, `SELECT advice_run FROM advisor_requests WHERE run_id=? AND advice_run IS NOT NULL`, run.ID).Scan(&request); err != nil {
		return err
	}
	body, err := attemptChoiceBody(ctx, tx, run)
	if err != nil {
		return err
	}
	if _, err = advisorParent(ctx, tx, run.ParentRun, request, "failure", body); err != nil {
		return err
	}
	var value advisorValue
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		return err
	}
	if err := value.check(request, "failure", run.Status); err != nil {
		return err
	}
	if run.Status != "succeeded" || d.CallID != value.CallID || d.Situation != body || d.Choice != run.Result || d.Reason != value.Reason || len(d.Paths) != 0 {
		return fmt.Errorf("failure decision must equal its submitted advisor result and source")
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

func (value advisorValue) checkAttemptChoice() error {
	if strings.TrimSpace(value.CallID) == "" || strings.TrimSpace(value.Reason) == "" {
		return fmt.Errorf("failure choice requires call_id and reason")
	}
	if value.Verdict == "human" {
		if len(value.Split) != 0 {
			return fmt.Errorf("human choice cannot contain split")
		}
		return value.checkTaskQuestion()
	}
	if strings.TrimSpace(value.Instruction) == "" {
		return fmt.Errorf("failure choice requires next approach")
	}
	switch value.Verdict {
	case "continue":
		if len(value.Split) == 0 {
			return nil
		}
	case "split":
		var split struct {
			Tasks       []json.RawMessage `json:"tasks"`
			Integration string            `json:"integration_spec"`
		}
		if err := json.Unmarshal(value.Split, &split); err == nil && len(split.Tasks) > 0 && strings.TrimSpace(split.Integration) != "" {
			return nil
		}
	}
	return fmt.Errorf("failure choice requires continue, split or human with matching content")
}
