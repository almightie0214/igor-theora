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
	err = tx.QueryRowContext(ctx, `SELECT definition_hash,command_generation,at FROM attempt_advice WHERE run_id=?`, run.ID).Scan(&out.DefinitionHash, &out.CommandGeneration, &at)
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
	// A publication answer that was never observed leaves the merge to be confirmed, not the attempt exhausted.
	unknown, err := publicationUnknown(run.Result)
	if err != nil {
		return run, fmt.Errorf("decode failed source result: %w", err)
	}
	if unknown || !graph.ConsumesAttempt(run.Failure) {
		return run, fmt.Errorf("attempt advice requires a consuming failure")
	}
	return run, nil
}

// ExhaustedFailure reports a failed run that ends its attempt: a consuming failure whose publication answer is known.
func ExhaustedFailure(run Run) (bool, error) {
	if run.Status != "failed" || !graph.ConsumesAttempt(run.Failure) {
		return false, nil
	}
	unknown, err := publicationUnknown(run.Result)
	return !unknown, err
}

func publicationUnknown(result string) (bool, error) {
	var value struct {
		PublicationUnknown bool `json:"publication_unknown"`
	}
	if result == "" {
		return false, nil
	}
	if err := json.Unmarshal([]byte(result), &value); err != nil {
		return false, err
	}
	return value.PublicationUnknown, nil
}

// Auxiliary roots can refer to the Task but do not own its attempt result.
func AttemptExecutionRoot(run Run) bool {
	if run.ParentRun != 0 || run.Stage == "gate" && filepath.Base(run.Worktree) == "integration" {
		return false
	}
	switch run.Stage {
	case "grade", "goal_review", "curate", "design", "retro", "design_review", "check", "wiki", "advisor":
		return false
	}
	return true
}

func attemptAdviceIdentity(ctx context.Context, tx *sql.Tx, run Run) (AttemptAdvice, error) {
	identity := AttemptAdvice{SourceRun: run.ID, Goal: run.GoalID, Task: run.TaskID, Attempt: run.Attempt}
	var definition string
	err := tx.QueryRowContext(ctx, humanExecutionSQL(runTaskSQL("?1"))+`SELECT t.command_generation,
 json_array(g.title,g.spec,g.design,t.title,t.spec,t.touches,t.allowed,t.checks,t.brief,t.compare,t.reverts,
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
	return nil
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
	if advice.CommandGeneration != identity.CommandGeneration {
		var stopped bool
		if err := tx.QueryRowContext(ctx, `SELECT execution_selected=0 AND status='running' AND attempt=? FROM tasks WHERE goal_id=? AND id=?`, run.Attempt, run.GoalID, run.TaskID).Scan(&stopped); err != nil {
			return err
		}
		if stopped {
			return ErrTaskInputStopped
		}
		return fmt.Errorf("failure source execution generation changed")
	}
	if advice.DefinitionHash != identity.DefinitionHash {
		return fmt.Errorf("%w: failure source definition changed", ErrFailureSourceChanged)
	}
	return nil
}

func (value advisorValue) checkAttemptChoice() error {
	if strings.TrimSpace(value.CallID) == "" || strings.TrimSpace(value.Reason) == "" || strings.TrimSpace(value.Instruction) == "" {
		return fmt.Errorf("failure choice requires call_id, reason and instruction")
	}
	if value.Verdict != "split" {
		return fmt.Errorf("failure choice requires a split verdict")
	}
	var split struct {
		Tasks       []json.RawMessage `json:"tasks"`
		Integration string            `json:"integration_spec"`
	}
	if err := json.Unmarshal(value.Split, &split); err == nil && len(split.Tasks) > 0 && strings.TrimSpace(split.Integration) != "" {
		return nil
	}
	return fmt.Errorf("split choice requires tasks and integration_spec")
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
	if identity.CommandGeneration == out.CommandGeneration {
		return out, nil
	}
	if identity.CommandGeneration < out.CommandGeneration {
		return out, fmt.Errorf("failure admission generation moved backwards")
	}
	identity.At = at.UTC().Truncate(time.Second)
	result, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET definition_hash=?,command_generation=?,at=? WHERE run_id=?`, identity.DefinitionHash, identity.CommandGeneration, timestamp(at), sourceID)
	if err := affected(result, err, "update attempt advice"); err != nil {
		return identity, err
	}
	return identity, tx.Commit()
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
		verdict, _, err := attemptChoiceApplied(ctx, tx, source)
		if err != nil {
			return 0, err
		}
		if verdict == "" {
			if sourceID != 0 && sourceID != source.ID {
				return 0, fmt.Errorf("multiple unresolved failure requests")
			}
			sourceID = source.ID
		}
	}
	return sourceID, nil
}

// attemptChoiceApplied reports the applied verdict and, for a split, its decision.
func attemptChoiceApplied(ctx context.Context, tx *sql.Tx, source Run) (verdict string, decision int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(applied_verdict,''),COALESCE(applied_decision,0) FROM attempt_advice WHERE run_id=?`, source.ID).Scan(&verdict, &decision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	return verdict, decision, err
}
