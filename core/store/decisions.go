package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	data, err := json.Marshal(struct {
		Decision Decision `json:"decision"`
	}{d})
	if err != nil {
		return out, fmt.Errorf("encode decision: %w", err)
	}
	if err = decisionOwner(ctx, tx, d); err != nil {
		return out, err
	}
	if err = decisionReferences(ctx, tx, d); err != nil {
		return out, err
	}
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT seq,json_remove(payload,'$.advisor_enabled') FROM events WHERE run_id=? AND kind='note'
 AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.decision.call_id') END=? ORDER BY seq LIMIT 1`, d.RunID, d.CallID).Scan(&d.Seq, &existing)
	if err == nil {
		if existing != string(data) {
			return out, &DecisionInputError{Reason: "decision call_id already has different content"}
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		result, insertErr := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',
 CASE WHEN (SELECT task_inputs_active FROM run_control WHERE id=1)=1 THEN json_set(?,'$.advisor_enabled',json('true')) ELSE ? END)`, d.RunID, timestamp(at), string(data), string(data))
		if insertErr != nil {
			return out, fmt.Errorf("record decision: %w", insertErr)
		}
		if d.Seq, err = result.LastInsertId(); err != nil {
			return out, fmt.Errorf("read decision sequence: %w", err)
		}
	} else {
		return out, fmt.Errorf("find decision: %w", err)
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

const decisionsWhere = `e.kind='note' AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.decision')='object' ELSE 0 END`

func (s *Store) Decisions(ctx context.Context, ref graph.TaskRef) ([]Decision, error) {
	return decisionRows(ctx, s.db, ` AND json_extract(e.payload,'$.decision.goal')=? AND json_extract(e.payload,'$.decision.task')=?`, ref.GoalID, ref.ID)
}

func decisionRows(ctx context.Context, q designQuery, where string, args ...any) ([]Decision, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.seq,json_extract(e.payload,'$.decision') FROM events e WHERE `+decisionsWhere+where+` ORDER BY e.seq`, args...)
	if err != nil {
		return nil, fmt.Errorf("query decisions: %w", err)
	}
	defer rows.Close()
	var decisions []Decision
	for rows.Next() {
		var seq int64
		var data string
		if err := rows.Scan(&seq, &data); err != nil {
			return nil, fmt.Errorf("read decision: %w", err)
		}
		var d Decision
		if err := json.Unmarshal([]byte(data), &d); err != nil {
			return nil, fmt.Errorf("decode decision: %w", err)
		}
		d.Seq = seq
		decisions = append(decisions, d)
	}
	return decisions, rows.Err()
}

func (s *Store) DecisionTasks(ctx context.Context) ([]graph.TaskRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT json_extract(e.payload,'$.decision.goal'),json_extract(e.payload,'$.decision.task')
 FROM events e WHERE `+decisionsWhere+` GROUP BY 1,2 ORDER BY MIN(e.seq)`)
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
