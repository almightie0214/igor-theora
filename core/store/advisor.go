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
	if !map[string]bool{"decision": true, "question": true, "failure": true}[kind] || strings.TrimSpace(body) == "" || at.IsZero() {
		return out, fmt.Errorf("advisor requires decision, question or failure, body and start time")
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
	out, err = priorAdvisor(ctx, tx, parentID, sourceID, kind, body)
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
	 VALUES(?,?,?,?,'advisor','running',?,?,NULLIF(?,''),NULLIF(?,''))`, LanesGoal, LanesTask, parent.Attempt, parent.Round, timestamp(at), parentID, parent.Worktree, parent.BaseCommit)
	if err != nil {
		return Run{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Run{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',json_object('advisor_request',json_object('id',?,'kind',?,'body',?)))`, id, timestamp(at), sourceID, kind, body); err != nil {
		return Run{}, err
	}
	return scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", id))
}

func advisorParent(ctx context.Context, tx *sql.Tx, parentID, sourceID int64, kind, body string) (Run, error) {
	parent, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", parentID))
	if err != nil {
		return Run{}, err
	}
	if kind != "failure" && parent.Stage != "implement" {
		return Run{}, fmt.Errorf("advisor source must belong to an implement run")
	}
	var eventKind, payload string
	if err = tx.QueryRowContext(ctx, "SELECT kind,payload FROM events WHERE seq=? AND run_id=?", sourceID, parentID).Scan(&eventKind, &payload); err != nil {
		return Run{}, err
	}
	if eventKind != "note" || payload != body {
		return Run{}, fmt.Errorf("advisor body must equal its recorded source note")
	}
	if err := checkAdvisorSource(ctx, tx, parentID, kind, payload); err != nil {
		return Run{}, err
	}
	return parent, nil
}

func checkAdvisorSource(ctx context.Context, tx *sql.Tx, parentID int64, kind, payload string) error {
	if kind == "failure" {
		return checkFailureSource(ctx, tx, parentID, payload)
	}
	var note struct {
		Decision *Decision `json:"decision"`
		Question *string   `json:"advisor_question"`
	}
	if err := json.Unmarshal([]byte(payload), &note); err != nil {
		return &DecisionInputError{Reason: fmt.Sprintf("decode advisor source: %v", err)}
	}
	switch {
	case kind == "decision" && note.Decision != nil && note.Question == nil:
		d := *note.Decision
		if d.RunID != parentID || d.CallID == "" || strings.TrimSpace(d.Situation) == "" || strings.TrimSpace(d.Choice) == "" || strings.TrimSpace(d.Reason) == "" {
			return &DecisionInputError{Reason: "advisor decision requires its recorded identity and content"}
		}
		return decisionOwner(ctx, tx, d)
	case kind == "question" && note.Question != nil && note.Decision == nil && strings.TrimSpace(*note.Question) != "":
		return nil
	default:
		return &DecisionInputError{Reason: "advisor kind must match a recorded decision or question"}
	}
}

const advisorPriorSQL = "SELECT " + runColumns + ` FROM runs WHERE parent_run=? AND stage='advisor' AND EXISTS (
 SELECT 1 FROM events WHERE run_id=runs.id AND kind='note' AND json_valid(payload) AND payload->>'$.advisor_request.id'=?) ORDER BY id DESC LIMIT 1`

func priorAdvisor(ctx context.Context, tx *sql.Tx, parentID, sourceID int64, kind, body string) (Run, error) {
	out, err := scanRun(tx.QueryRowContext(ctx, advisorPriorSQL, parentID, sourceID))
	if err == nil {
		var oldKind, oldBody string
		if err = tx.QueryRowContext(ctx, `SELECT payload->>'$.advisor_request.kind',payload->>'$.advisor_request.body' FROM events WHERE run_id=? AND kind='note' AND payload->>'$.advisor_request.id'=?`, out.ID, sourceID).Scan(&oldKind, &oldBody); err != nil {
			return Run{}, err
		}
		if oldKind != kind || oldBody != body {
			return Run{}, fmt.Errorf("advisor request already has different content")
		}
	} else if !errors.Is(err, ErrRunNotFound) {
		return Run{}, err
	}
	return out, nil
}

func (s *Store) FinishAdvisor(ctx context.Context, id int64, status string, fail graph.Failure, result string, usage Usage, at time.Time) error {
	return s.endAdvisor(ctx, id, status, fail, result, usage, at, false)
}

// FailAdvisor closes an abandoned execution without replacing a committed choice.
func (s *Store) FailAdvisor(ctx context.Context, id int64, fail graph.Failure, result string, usage Usage, at time.Time) error {
	status := "failed"
	if fail == graph.Interrupted {
		status = "interrupted"
	}
	return s.endAdvisor(ctx, id, status, fail, result, usage, at, true)
}

func (s *Store) endAdvisor(ctx context.Context, id int64, status string, fail graph.Failure, result string, usage Usage, at time.Time, onlyRunning bool) (err error) {
	if err = checkRunFinish(status, fail, usage); err != nil {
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
	if err = finishAdvisor(ctx, tx, run, status, fail, result, usage, at); err != nil {
		return err
	}
	return tx.Commit()
}

func finishAdvisor(ctx context.Context, tx *sql.Tx, run Run, status string, fail graph.Failure, result string, usage Usage, at time.Time) error {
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
		if err := finishRun(ctx, tx, run.ID, status, fail, result, usage, at); err != nil {
			return err
		}
		run.Status, run.Result, run.FinishedAt = status, result, at
	}
	if run.Status != "interrupted" {
		return linkAdvisorResult(ctx, tx, run)
	}
	return nil
}

func linkAdvisorResult(ctx context.Context, tx *sql.Tx, run Run) error {
	var request int64
	var kind, body string
	if err := tx.QueryRowContext(ctx, `SELECT payload->>'$.advisor_request.id',payload->>'$.advisor_request.kind',payload->>'$.advisor_request.body' FROM events WHERE run_id=? AND kind='note' AND json_type(payload,'$.advisor_request')='object' ORDER BY seq LIMIT 1`, run.ID).Scan(&request, &kind, &body); err != nil {
		return err
	}
	if _, err := advisorParent(ctx, tx, run.ParentRun, request, kind, body); err != nil {
		return err
	}
	var value advisorValue
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		return fmt.Errorf("decode advisor result: %w", err)
	}
	if err := value.check(request, kind, run.Status); err != nil {
		return err
	}
	seq, err := advisorResultEvent(ctx, tx, run)
	if err != nil {
		return err
	}
	if kind == "failure" {
		if err := recordAttemptChoice(ctx, tx, run, body, value); err != nil {
			return err
		}
	}
	if run.Status == "succeeded" && value.Verdict == "human" {
		_, err = tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload)
	 SELECT ?,?,'note',json_object('human_question',json(?)) WHERE NOT EXISTS (
	 SELECT 1 FROM events WHERE run_id=? AND kind='note' AND json_type(payload,'$.human_question')='object')`, run.ID, timestamp(run.FinishedAt), run.Result, run.ID)
		return err
	}
	if kind == "failure" || run.Status == "succeeded" && value.Verdict == "ok" {
		return nil
	}
	inputKind := "advisor_answer"
	if run.Status == "succeeded" && value.Verdict == "redirect" {
		inputKind = "redirect"
	}
	_, err = tx.ExecContext(ctx, advisorInputSQL(), run.ParentRun, inputKind, run.Result, timestamp(run.FinishedAt), seq, nullAdvisorSource(kind == "decision", request), nullAdvisorSource(kind == "question", request), run.ID)
	return err
}

func advisorResultEvent(ctx context.Context, tx *sql.Tx, run Run) (seq int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT seq FROM events WHERE run_id=? AND kind='note' AND json_type(payload,'$.advisor_result')='object' ORDER BY seq LIMIT 1`, run.ID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',json_object('advisor_result',json(?)))`, run.ID, timestamp(run.FinishedAt), run.Result)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	return seq, err
}

func advisorInputSQL() string {
	return `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_decision,source_question,source_run)
 SELECT goal_id,task_id,?2,?3,?4,?5,?6,?7,?8 FROM (` + runTaskSQL("?1") + `) WHERE 1
 ON CONFLICT(source_event) DO NOTHING`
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
