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

func (s *Store) LatestAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID int64) (out AttemptAdvice, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, source)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(out)
	if err == nil {
		err = checkFailureSource(ctx, tx, sourceID, string(body))
	}
	return out, err
}

// The answer remains queued for the next real implementation; this only links judgment.
func (s *Store) ContinueAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID, childID, generation int64, at time.Time) (out AttemptAdvice, err error) {
	if at.IsZero() {
		return out, fmt.Errorf("failure follow-up requires time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	body, input, err := attemptHumanAnswer(ctx, tx, source, childID)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, source)
	if err != nil {
		return out, err
	}
	if err := checkFailureSource(ctx, tx, sourceID, body); err != nil {
		return out, err
	}
	if out.AnswerInput == input {
		return out, nil
	}
	identity, err := attemptAdviceAdmission(ctx, tx, source, generation)
	if err != nil {
		return out, err
	}
	if input <= out.AnswerInput {
		return out, fmt.Errorf("failure answer moved backwards")
	}
	identity.AnswerInput = input
	out, err = appendAttemptAdvice(ctx, tx, identity, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// Answers are linked by durable input and question identities. The preceding
// judgment's decision retains its submitted snapshot, including earlier answers.
func checkAttemptAnswer(ctx context.Context, tx *sql.Tx, source Run, payload string) error {
	for {
		var advice AttemptAdvice
		if err := json.Unmarshal([]byte(payload), &advice); err != nil {
			return err
		}
		if advice.AnswerInput == 0 {
			return nil
		}
		var child int64
		if err := tx.QueryRowContext(ctx, `SELECT q.advisor_run FROM task_inputs i JOIN human_questions q ON q.id=i.source_question WHERE i.id=?`, advice.AnswerInput).Scan(&child); err != nil {
			return err
		}
		body, input, err := attemptHumanAnswer(ctx, tx, source, child)
		if err != nil {
			return err
		}
		var prior AttemptAdvice
		if err := json.Unmarshal([]byte(body), &prior); err != nil {
			return err
		}
		if input != advice.AnswerInput || prior.AnswerInput >= input {
			return fmt.Errorf("failure follow-up does not match its preceding human answer")
		}
		payload = body
	}
}

func attemptHumanAnswer(ctx context.Context, tx *sql.Tx, source Run, childID int64) (body string, input int64, err error) {
	var result string
	err = tx.QueryRowContext(ctx, `SELECT d.situation,r.result
 FROM runs r JOIN advisor_requests ar ON ar.run_id=r.id JOIN decisions d ON d.run_id=r.id
 WHERE r.id=? AND r.parent_run=? AND r.goal_id=? AND r.task_id=? AND r.attempt=? AND r.round=?
 AND r.stage='advisor' AND r.status='succeeded' AND ar.advice_run=?`, childID, source.ID, LanesGoal, LanesTask, source.Attempt, source.Round, source.ID).Scan(&body, &result)
	if err != nil {
		return
	}
	if err = checkAttemptAdvice(source, body); err != nil {
		return
	}
	var value advisorValue
	if err = json.Unmarshal([]byte(result), &value); err != nil {
		return
	}
	if err = value.check(source.ID, "failure", "succeeded"); err != nil {
		return
	}
	if value.Verdict != "human" {
		err = fmt.Errorf("follow-up requires a human failure choice")
		return
	}
	var userRequest sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT i.id,t.request_id FROM human_questions q JOIN task_inputs i ON i.source_question=q.id
 LEFT JOIN design_turns t ON t.id=i.source_turn
 WHERE q.advisor_run=? AND i.goal_id=? AND i.task_id=? AND i.kind='human_answer'
 AND (i.source_turn IS NULL AND EXISTS(SELECT 1 FROM (`+runTaskSQL("i.source_run")+`) owner WHERE owner.goal_id=i.goal_id AND owner.task_id=i.task_id)
 OR EXISTS(SELECT 1 FROM design_chats c JOIN runs writer ON writer.id=t.run_id
 WHERE c.id=t.chat_id AND c.task_goal_id=i.goal_id AND c.task_id=i.task_id
 AND writer.stage='design' AND writer.goal_id=? AND writer.task_id=? AND t.kind IN ('','answer')
 AND (t.kind='' OR EXISTS(SELECT 1 FROM design_turns chosen WHERE chosen.id=t.source_turn_id AND chosen.chat_id=c.id AND chosen.decision IS NOT NULL))))
 ORDER BY i.id LIMIT 1`, childID, source.GoalID, source.TaskID, DesignGoal, DesignTask).Scan(&input, &userRequest)
	if err == nil && userRequest.Valid {
		err = checkDesignUserRequest(userRequest.String)
	}
	return
}

func appendAttemptAdvice(ctx context.Context, tx *sql.Tx, advice AttemptAdvice, at time.Time) (AttemptAdvice, error) {
	advice.At = at.UTC().Truncate(time.Second)
	result, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET definition_hash=?,command_generation=?,answer_input=NULLIF(?,0),at=? WHERE run_id=?`, advice.DefinitionHash, advice.CommandGeneration, advice.AnswerInput, timestamp(at), advice.SourceRun)
	return advice, affected(result, err, "update attempt advice")
}

// A newly admitted job can replace stale authority, never an already running judgment.
func (s *Store) StartAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID, generation int64, at time.Time) (out AttemptAdvice, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	identity, err := attemptAdviceAdmission(ctx, tx, source, generation)
	if err != nil {
		return out, err
	}
	out, err = readAttemptAdvice(ctx, tx, source)
	if err != nil {
		return out, err
	}
	body, err := attemptAdviceBody(ctx, tx, source)
	if err != nil {
		return out, err
	}
	if err := checkFailureSource(ctx, tx, sourceID, body); err != nil {
		return out, err
	}
	var human bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r JOIN advisor_requests a ON a.run_id=r.id
 WHERE r.parent_run=? AND r.stage='advisor' AND r.status='succeeded' AND r.result->>'$.verdict'='human'
 AND a.advice_run=r.parent_run AND r.id>COALESCE((SELECT q.advisor_run FROM task_inputs i JOIN human_questions q ON q.id=i.source_question WHERE i.id=?),0))`, sourceID, out.AnswerInput).Scan(&human); err != nil {
		return out, err
	}
	if human || identity.CommandGeneration == out.CommandGeneration {
		return out, nil
	}
	if identity.CommandGeneration < out.CommandGeneration {
		return out, fmt.Errorf("failure admission generation moved backwards")
	}
	identity.AnswerInput = out.AnswerInput
	out, err = appendAttemptAdvice(ctx, tx, identity, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) AttemptChoiceApplied(ctx context.Context, ref graph.TaskRef, sourceID int64) (applied bool, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return false, err
	}
	seq, err := attemptChoiceApplied(ctx, tx, source)
	return seq != 0, err
}

// PendingAttemptChoice reads the current attempt before ordinary stage restoration.
// Invalid source rows are errors, not an absent choice.
func (s *Store) PendingAttemptChoice(ctx context.Context, ref graph.TaskRef) (sourceID int64, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, humanExecutionSQL(humanTaskSQL)+`SELECT r.id FROM execution_runs r
 JOIN attempt_advice a ON a.run_id=r.id WHERE r.parent_run IS NULL ORDER BY r.id`, ref.GoalID, ref.ID)
	if err != nil {
		return 0, err
	}
	var requests []int64
	for rows.Next() {
		var item int64
		if err := rows.Scan(&item); err != nil {
			rows.Close()
			return 0, err
		}
		requests = append(requests, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	for _, item := range requests {
		source, err := attemptAdviceSource(ctx, tx, ref, item)
		if err != nil {
			return 0, err
		}
		body, err := attemptAdviceBody(ctx, tx, source)
		if err != nil {
			return 0, err
		}
		if err := checkFailureSource(ctx, tx, source.ID, body); err != nil {
			return 0, err
		}
		applied, err := attemptChoiceApplied(ctx, tx, source)
		if err != nil {
			return 0, err
		}
		if applied == 0 {
			if sourceID != 0 && sourceID != source.ID {
				return 0, fmt.Errorf("multiple unresolved failure requests")
			}
			sourceID = source.ID
		}
	}
	return sourceID, nil
}

func attemptChoiceApplied(ctx context.Context, tx *sql.Tx, source Run) (int64, error) {
	var seq int64
	var verdict string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(applied_decision,0),COALESCE(applied_verdict,'') FROM attempt_advice WHERE run_id=?`, source.ID).Scan(&seq, &verdict)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if seq != 0 {
		_, err = attemptChoiceDecision(ctx, tx, source, seq, verdict)
	}
	return seq, err
}
