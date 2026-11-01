package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type Decision struct {
	Seq            int64    `json:"-"`
	RunID          int64    `json:"run_id"`
	Goal           string   `json:"goal"`
	Task           string   `json:"task"`
	CallID         string   `json:"call_id"`
	Situation      string   `json:"situation"`
	Choice         string   `json:"choice"`
	Reason         string   `json:"reason"`
	Attempt        int      `json:"attempt"`
	Round          int      `json:"round"`
	Lane           bool     `json:"lane"`
	Paths          []string `json:"paths"`
	SourceDecision int64    `json:"source_decision,omitempty"`
	SourceInput    int64    `json:"source_input,omitempty"`
}

func (s *Store) RecordDecision(ctx context.Context, d Decision, at time.Time) (out Decision, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("begin decision: %w", err)
	}
	defer rollback(tx, &err)
	out, err = recordDecision(ctx, tx, d, at)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func recordDecision(ctx context.Context, tx *sql.Tx, d Decision, at time.Time) (out Decision, err error) {
	if d.RunID <= 0 || d.CallID == "" {
		return out, &DecisionInputError{Reason: "decision requires run and call_id"}
	}
	d.Seq = 0
	if len(d.Paths) == 0 {
		d.Paths = nil
	}
	paths := "[]"
	if len(d.Paths) > 0 {
		data, err := json.Marshal(d.Paths)
		if err != nil {
			return out, fmt.Errorf("encode decision paths: %w", err)
		}
		paths = string(data)
	}
	if err = decisionOwner(ctx, tx, d); err != nil {
		return out, err
	}
	if err = decisionReferences(ctx, tx, d); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO decisions(run_id,goal_id,task_id,call_id,situation,choice,reason,paths,source_decision,source_input,at)
 VALUES(?,?,?,?,?,?,?,?,NULLIF(?,0),NULLIF(?,0),?) ON CONFLICT(run_id,call_id) DO NOTHING`, d.RunID, d.Goal, d.Task, d.CallID, d.Situation, d.Choice, d.Reason, paths, d.SourceDecision, d.SourceInput, timestamp(at)); err != nil {
		return out, fmt.Errorf("record decision: %w", err)
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT id,situation=? AND choice=? AND reason=? AND paths=? AND
 COALESCE(source_decision,0)=? AND COALESCE(source_input,0)=? FROM decisions WHERE run_id=? AND call_id=?`, d.Situation, d.Choice, d.Reason, paths, d.SourceDecision, d.SourceInput, d.RunID, d.CallID).Scan(&d.Seq, &same)
	if err != nil {
		return out, fmt.Errorf("find decision: %w", err)
	}
	if !same {
		return out, &DecisionInputError{Reason: "decision call_id already has different content"}
	}
	return d, nil
}

func decisionOwner(ctx context.Context, tx *sql.Tx, d Decision) error {
	var goal, task, stage string
	var attempt, round int
	var parent int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(p.goal_id,r.goal_id),COALESCE(p.task_id,r.task_id),
 r.attempt,r.round,COALESCE(r.parent_run,0),r.stage FROM runs r LEFT JOIN runs p ON p.id=r.parent_run WHERE r.id=?`, d.RunID).
		Scan(&goal, &task, &attempt, &round, &parent, &stage)
	if err != nil {
		return decisionReadError(err, "decision run does not exist")
	}
	if goal != d.Goal || task != d.Task || attempt != d.Attempt || round != d.Round {
		return &DecisionInputError{Reason: "decision ownership does not match run"}
	}
	if stage == "advisor" && !d.Lane {
		return attemptDecisionOwner(ctx, tx, d)
	}
	if (parent != 0) != d.Lane || stage != "implement" {
		return &DecisionInputError{Reason: "decision ownership does not match run"}
	}
	return nil
}

const decisionColumns = `d.id,d.run_id,d.goal_id,d.task_id,d.call_id,d.situation,d.choice,d.reason,d.paths,
 COALESCE(d.source_decision,0),COALESCE(d.source_input,0),r.attempt,r.round,(r.parent_run IS NOT NULL AND r.stage='implement')`

func (s *Store) Decisions(ctx context.Context, ref graph.TaskRef) ([]Decision, error) {
	return decisionRows(ctx, s.db, ` AND d.goal_id=? AND d.task_id=?`, ref.GoalID, ref.ID)
}

func decisionRows(ctx context.Context, q designQuery, where string, args ...any) ([]Decision, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+decisionColumns+`
 FROM decisions d JOIN runs r ON r.id=d.run_id WHERE 1`+where+` ORDER BY d.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query decisions: %w", err)
	}
	defer rows.Close()
	var decisions []Decision
	for rows.Next() {
		var d Decision
		var paths string
		if err := rows.Scan(&d.Seq, &d.RunID, &d.Goal, &d.Task, &d.CallID, &d.Situation, &d.Choice, &d.Reason, &paths,
			&d.SourceDecision, &d.SourceInput, &d.Attempt, &d.Round, &d.Lane); err != nil {
			return nil, fmt.Errorf("read decision: %w", err)
		}
		if err := json.Unmarshal([]byte(paths), &d.Paths); err != nil {
			return nil, fmt.Errorf("decode decision paths: %w", err)
		}
		if len(d.Paths) == 0 {
			d.Paths = nil
		}
		decisions = append(decisions, d)
	}
	return decisions, rows.Err()
}

func (s *Store) DecisionTasks(ctx context.Context) ([]graph.TaskRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT goal_id,task_id FROM decisions GROUP BY goal_id,task_id ORDER BY MIN(id)`)
	if err != nil {
		return nil, fmt.Errorf("query decision tasks: %w", err)
	}
	defer rows.Close()
	var refs []graph.TaskRef
	for rows.Next() {
		var ref graph.TaskRef
		if err := rows.Scan(&ref.GoalID, &ref.ID); err != nil {
			return nil, fmt.Errorf("read decision task: %w", err)
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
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
