package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var ErrDecisionNotFound = errors.New("decision not found")

type DecisionQuery struct {
	Goal, Task, Verdict, Q string
	Page                   int
}

type DecisionRow struct {
	Seq       string `json:"seq"`
	Goal      string `json:"goal"`
	Task      string `json:"task"`
	GoalTitle string `json:"goal_title"`
	TaskTitle string `json:"task_title"`
	Situation string `json:"situation"`
	Choice    string `json:"choice"`
	Verdict   string `json:"verdict"`
	At        string `json:"at"`
}

type DecisionPage struct {
	Rows        []DecisionRow `json:"rows"`
	Total       int           `json:"total"`
	Page        int           `json:"page"`
	GoalOptions []string      `json:"goal_options"`
}

type DecisionAdvice struct {
	RunID         string                 `json:"run_id"`
	RequestID     string                 `json:"request_id"`
	Status        string                 `json:"status"`
	RunStatus     string                 `json:"run_status"`
	Result        string                 `json:"result"`
	StartedAt     string                 `json:"started_at"`
	FinishedAt    string                 `json:"finished_at"`
	Instruction   string                 `json:"instruction"`
	HumanQuestion *DecisionHumanQuestion `json:"human_question,omitempty"`
}

type DecisionView struct {
	DecisionRow
	RunID          string             `json:"run_id"`
	ParentRun      string             `json:"parent_run,omitempty"`
	Attempt        int                `json:"attempt"`
	Round          int                `json:"round"`
	Lane           bool               `json:"lane"`
	Reason         string             `json:"reason"`
	Paths          []string           `json:"paths"`
	Advice         []DecisionAdvice   `json:"advice"`
	ResponseStatus string             `json:"response_status"`
	QuestionStatus string             `json:"question_status"`
	TaskChat       string             `json:"task_chat,omitempty"`
	SourceDecision string             `json:"source_decision,omitempty"`
	SourceInput    string             `json:"source_input,omitempty"`
	Responses      []DecisionResponse `json:"responses"`
	Questions      []DecisionQuestion `json:"questions"`
}

func (s *Store) DecisionList(ctx context.Context, query DecisionQuery) (page DecisionPage, err error) {
	if query.Page < 1 || (query.Task != "" && query.Goal == "") {
		return page, errors.New("decision query requires a positive page and a goal for task")
	}
	switch query.Verdict {
	case "", "waiting", "running", "ok", "redirect", "error", "unrecorded":
	default:
		return page, errors.New("invalid decision verdict")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer rollback(tx, &err)
	page, err = decisionPage(ctx, tx, query)
	if err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func (s *Store) DecisionDetail(ctx context.Context, seq int64) (view DecisionView, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return view, err
	}
	defer rollback(tx, &err)
	decisions, err := decisionRows(ctx, tx, " AND d.id=?", seq)
	if err != nil {
		return view, err
	}
	if len(decisions) == 0 {
		return view, ErrDecisionNotFound
	}
	view, err = projectDecision(ctx, tx, decisions[0])
	if err != nil {
		return view, err
	}
	return view, tx.Commit()
}

func decisionPage(ctx context.Context, tx *sql.Tx, query DecisionQuery) (DecisionPage, error) {
	page := DecisionPage{Rows: []DecisionRow{}, Page: query.Page, GoalOptions: []string{}}
	decisions, err := decisionRows(ctx, tx, "")
	if err != nil {
		return page, err
	}
	goals := map[string]bool{}
	for i := len(decisions) - 1; i >= 0; i-- {
		view, err := projectDecision(ctx, tx, decisions[i])
		if err != nil {
			return page, fmt.Errorf("project D%d: %w", decisions[i].Seq, err)
		}
		goals[view.Goal] = true
		if !decisionMatches(view, query) {
			continue
		}
		// Division avoids overflowing an offset for an arbitrarily large valid page.
		if page.Total/50 == query.Page-1 {
			page.Rows = append(page.Rows, view.DecisionRow)
		}
		page.Total++
	}
	for goal := range goals {
		page.GoalOptions = append(page.GoalOptions, goal)
	}
	sort.Strings(page.GoalOptions)
	return page, nil
}

func decisionMatches(view DecisionView, query DecisionQuery) bool {
	if (query.Goal != "" && query.Goal != view.Goal) || (query.Task != "" && query.Task != view.Task) || (query.Verdict != "" && query.Verdict != view.Verdict) {
		return false
	}
	text := strings.Join([]string{"D" + view.Seq, view.Goal, view.Task, view.GoalTitle, view.TaskTitle, view.Situation, view.Choice, view.Reason}, "\n")
	for _, advice := range view.Advice {
		text += "\n" + advice.Instruction
	}
	for _, response := range view.Responses {
		text += "\n" + response.Situation + "\n" + response.Choice + "\n" + response.Reason
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(query.Q))
}

func projectDecision(ctx context.Context, tx *sql.Tx, d Decision) (view DecisionView, err error) {
	if err = decisionOwner(ctx, tx, d); err != nil {
		return view, err
	}
	if err = decisionReferences(ctx, tx, d); err != nil {
		return view, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT g.title,t.title FROM goals g JOIN tasks t ON t.goal_id=g.id WHERE g.id=? AND t.id=?`, d.Goal, d.Task).Scan(&view.GoalTitle, &view.TaskTitle); err != nil {
		return view, err
	}
	view.Seq, view.RunID = strconv.FormatInt(d.Seq, 10), strconv.FormatInt(d.RunID, 10)
	view.Goal, view.Task = d.Goal, d.Task
	if err = tx.QueryRowContext(ctx, `SELECT at FROM decisions WHERE id=?`, d.Seq).Scan(&view.At); err != nil {
		return view, err
	}
	view.Situation, view.Choice, view.Reason, view.Paths = d.Situation, d.Choice, d.Reason, d.Paths
	view.Attempt, view.Round, view.Lane = d.Attempt, d.Round, d.Lane
	var parent int64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(parent_run,0) FROM runs WHERE id=?", d.RunID).Scan(&parent); err != nil {
		return view, err
	}
	if parent != 0 {
		view.ParentRun = strconv.FormatInt(parent, 10)
	}
	view.Advice, err = decisionAdvice(ctx, tx, d.RunID, d.Seq, "decision", "")
	if err != nil {
		return view, err
	}
	view.Verdict = "waiting"
	if len(view.Advice) != 0 {
		view.Verdict = view.Advice[len(view.Advice)-1].Status
	}
	if err = decisionHistory(ctx, tx, d, &view); err != nil {
		return view, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT CAST(id AS TEXT) FROM design_chats WHERE task_goal_id=? AND task_id=?),'')`, view.Goal, view.Task).Scan(&view.TaskChat)
	return view, err
}

func decisionAdvice(ctx context.Context, tx *sql.Tx, run, seq int64, kind, payload string) ([]DecisionAdvice, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.status,COALESCE(r.result,''),r.started_at,COALESCE(r.finished_at,'')
 FROM runs r JOIN advisor_requests a ON a.run_id=r.id
 WHERE r.stage='advisor' AND r.parent_run=? AND CASE ? WHEN 'decision' THEN a.decision_id ELSE a.question_id END=? ORDER BY r.id`, run, kind, seq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionAdvice{}
	for rows.Next() {
		if _, err := advisorParent(ctx, tx, run, seq, kind, payload); err != nil {
			return nil, err
		}
		var id int64
		var a DecisionAdvice
		if err := rows.Scan(&id, &a.Status, &a.Result, &a.StartedAt, &a.FinishedAt); err != nil {
			return nil, err
		}
		a.RunID, a.RequestID, a.RunStatus = strconv.FormatInt(id, 10), strconv.FormatInt(seq, 10), a.Status
		if err := a.projectResult(seq, kind); err != nil {
			return nil, err
		}
		if a.Status == "human" {
			a.HumanQuestion, err = decisionHumanQuestion(ctx, tx, id)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (a *DecisionAdvice) projectResult(seq int64, kind string) error {
	if a.Status == "running" {
		return nil
	}
	if a.Status == "interrupted" {
		a.Status = "error"
		return nil
	}
	var value advisorValue
	if err := json.Unmarshal([]byte(a.Result), &value); err != nil {
		return err
	}
	if err := value.check(seq, kind, a.Status); err != nil {
		return err
	}
	a.Instruction = value.Instruction
	if a.Status == "succeeded" {
		a.Status = value.Verdict
	} else {
		a.Status = "error"
	}
	return nil
}
