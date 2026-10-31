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

type attemptAdvice struct {
	SourceRun         int64  `json:"source_run"`
	Goal              string `json:"goal"`
	Task              string `json:"task"`
	Attempt           int    `json:"attempt"`
	DefinitionHash    string `json:"definition_hash"`
	CommandGeneration int64  `json:"command_generation"`
}

// RecordAttemptAdvice pins the failed source, not a preceding successful run.
// The execution owner excludes valid same-attempt continuations before calling.
func (s *Store) RecordAttemptAdvice(ctx context.Context, ref graph.TaskRef, sourceID int64, at time.Time) (out Event, err error) {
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

func recordAttemptAdvice(ctx context.Context, tx *sql.Tx, ref graph.TaskRef, sourceID int64, at time.Time) (out Event, err error) {
	run, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return out, err
	}
	var text string
	err = tx.QueryRowContext(ctx, `SELECT seq,at,payload FROM events WHERE run_id=? AND kind='note'
 AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.attempt_advice') END='object' ORDER BY seq LIMIT 1`, sourceID).Scan(&out.Seq, &text, &out.Payload)
	if err == nil {
		out.RunID, out.Kind = sourceID, "note"
		out.At, err = time.Parse(time.RFC3339, text)
		if err == nil {
			err = checkAttemptAdvice(run, out.Payload)
		}
		return out, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	identity, err := attemptAdviceIdentity(ctx, tx, run)
	if err != nil {
		return out, err
	}
	data, err := json.Marshal(struct {
		Advice attemptAdvice `json:"attempt_advice"`
	}{identity})
	if err != nil {
		return out, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, sourceID, timestamp(at), string(data))
	if err != nil {
		return out, err
	}
	out = Event{RunID: sourceID, At: at.UTC().Truncate(time.Second), Kind: "note", Payload: string(data)}
	out.Seq, err = result.LastInsertId()
	return out, err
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

func attemptAdviceIdentity(ctx context.Context, tx *sql.Tx, run Run) (attemptAdvice, error) {
	identity := attemptAdvice{SourceRun: run.ID, Goal: run.GoalID, Task: run.TaskID, Attempt: run.Attempt}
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
	var note struct {
		Advice *attemptAdvice `json:"attempt_advice"`
	}
	if err := json.Unmarshal([]byte(payload), &note); err != nil {
		return err
	}
	if note.Advice == nil {
		return fmt.Errorf("failure kind requires recorded attempt advice")
	}
	identity := *note.Advice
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
	var note struct {
		Advice attemptAdvice `json:"attempt_advice"`
	}
	if err := json.Unmarshal([]byte(payload), &note); err != nil {
		return err
	}
	if note.Advice != identity {
		if note.Advice.CommandGeneration != identity.CommandGeneration {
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
	var note struct {
		Advice attemptAdvice `json:"attempt_advice"`
	}
	if err := json.Unmarshal([]byte(body), &note); err != nil {
		return err
	}
	_, err := recordDecision(ctx, tx, Decision{RunID: run.ID, CallID: value.CallID, Goal: note.Advice.Goal, Task: note.Advice.Task,
		Attempt: run.Attempt, Round: run.Round, Situation: body, Choice: run.Result, Reason: value.Reason}, run.FinishedAt)
	return err
}

func attemptDecisionOwner(ctx context.Context, tx *sql.Tx, d Decision) error {
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", d.RunID))
	if err != nil {
		return err
	}
	var request int64
	var body string
	err = tx.QueryRowContext(ctx, `SELECT payload->>'$.advisor_request.id',payload->>'$.advisor_request.body'
 FROM events WHERE run_id=? AND kind='note' AND payload->>'$.advisor_request.kind'='failure' ORDER BY seq LIMIT 1`, run.ID).Scan(&request, &body)
	if err != nil {
		return err
	}
	_, err = advisorParent(ctx, tx, run.ParentRun, request, "failure", body)
	if err != nil {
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
	var kind, body string
	var request int64
	if err := tx.QueryRowContext(ctx, `SELECT payload->>'$.advisor_request.kind',payload->>'$.advisor_request.id',payload->>'$.advisor_request.body'
 FROM events WHERE run_id=? AND kind='note' AND json_type(payload,'$.advisor_request')='object' ORDER BY seq LIMIT 1`, run.ID).Scan(&kind, &request, &body); err != nil {
		return err
	}
	if kind != "failure" {
		return taskQuestionExecution(ctx, tx, run.ParentRun)
	}
	parent, err := advisorParent(ctx, tx, run.ParentRun, request, kind, body)
	if err != nil {
		return err
	}
	if err := currentAttemptAdvice(ctx, tx, parent, body); err != nil {
		return err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT t.status='running' AND t.execution_selected=1 AND c.task_inputs_active=1 FROM tasks t CROSS JOIN run_control c
 WHERE t.goal_id=? AND t.id=? AND c.id=1`, parent.GoalID, parent.TaskID).Scan(&active); err != nil {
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
