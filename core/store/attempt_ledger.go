package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"
	"unicode/utf8"
)

type AttemptRow struct {
	Goal            string    `json:"goal"`
	Task            string    `json:"task"`
	Source          string    `json:"source"`
	Arm             string    `json:"arm"`
	GoalSeq         int       `json:"goal_seq"`
	TaskSeq         int       `json:"task_seq"`
	Attempt         int       `json:"attempt"`
	Execution       int       `json:"execution"`
	Questions       int       `json:"questions"`
	Finished        bool      `json:"finished"`
	Models          []string  `json:"models"`
	Rounds          int       `json:"rounds"`
	Outcome         string    `json:"outcome"`
	Findings        int       `json:"findings"`
	Rejected        int       `json:"rejected"`
	Implement       Usage     `json:"implement"`
	Review          Usage     `json:"review"`
	Other           Usage     `json:"other"`
	GradeVerdict    string    `json:"grade"`
	GradeBlocking   int       `json:"grade_blocking"`
	GradeLines      *int      `json:"grade_lines"`
	Grade           Usage     `json:"grade_usage"`
	Lanes           int       `json:"lanes"`
	CauseFixed      int       `json:"cause_fixed"`
	CauseUnresolved int       `json:"cause_unresolved"`
	ImplementMin    float64   `json:"implement_min"`
	ReviewMin       float64   `json:"review_min"`
	GateMin         float64   `json:"gate_min"`
	WallMin         float64   `json:"wall_min"`
	SpecChars       int       `json:"spec_chars"`
	Touches         int       `json:"touches"`
	Allowed         int       `json:"allowed"`
	Deps            int       `json:"deps"`
	FirstRun        time.Time `json:"first_run"`
	LastRun         time.Time `json:"last_run"`
}

type attemptTask struct {
	row     AttemptRow
	status  string
	attempt int
	compare bool
}

type attemptRow struct {
	AttemptRow
	compare         bool
	lastReview      string
	onlyInterrupted bool
}

type attemptTaskKey struct{ goal, task string }

func (s *Store) GoalCreatedAt(ctx context.Context, id string) (time.Time, error) {
	var text string
	if err := s.db.QueryRowContext(ctx, "SELECT created_at FROM goals WHERE id=?", id).Scan(&text); err != nil {
		if err == sql.ErrNoRows {
			return time.Time{}, ErrGoalNotFound
		}
		return time.Time{}, fmt.Errorf("read goal creation time: %w", err)
	}
	at, err := time.Parse(time.RFC3339, text)
	return at, err
}

func (s *Store) AttemptLedger(ctx context.Context, since, until time.Time) (ledger []AttemptRow, err error) {
	if since.After(until) {
		return nil, fmt.Errorf("attempt ledger: since must not follow until")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin attempt ledger: %w", err)
	}
	defer rollback(tx, &err)
	tasks, err := readAttemptTasks(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := readAttemptRows(ctx, tx, tasks, until)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("finish attempt snapshot: %w", err)
	}
	ledger = make([]AttemptRow, 0, len(rows))
	for _, row := range rows {
		if row.FirstRun.Before(since) || row.FirstRun.After(until) {
			continue
		}
		row.WallMin = row.LastRun.Sub(row.FirstRun).Minutes()
		for _, minutes := range []*float64{&row.ImplementMin, &row.ReviewMin, &row.GateMin, &row.WallMin} {
			*minutes = math.Round(*minutes*10) / 10
		}
		ledger = append(ledger, row)
	}
	slices.SortStableFunc(ledger, func(a, b AttemptRow) int { return a.FirstRun.Compare(b.FirstRun) })
	return ledger, nil
}

func readAttemptTasks(ctx context.Context, tx *sql.Tx) (map[attemptTaskKey]attemptTask, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.goal_id,t.id,COALESCE(g.seq,0),COALESCE(t.seq,0),t.status,t.attempt,t.spec,t.compare,
		json_array_length(t.touches),json_array_length(t.allowed),
		(SELECT COUNT(*) FROM task_edges e WHERE e.goal_id=t.goal_id AND e.to_task=t.id)
		FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE g.id NOT IN `+reservedGoals)
	if err != nil {
		return nil, fmt.Errorf("query attempt tasks: %w", err)
	}
	defer rows.Close()
	tasks := make(map[attemptTaskKey]attemptTask)
	for rows.Next() {
		var task attemptTask
		var spec, meta string
		r := &task.row
		if err := rows.Scan(&r.Goal, &r.Task, &r.GoalSeq, &r.TaskSeq, &task.status, &task.attempt, &spec, &meta, &r.Touches, &r.Allowed, &r.Deps); err != nil {
			return nil, fmt.Errorf("read attempt task: %w", err)
		}
		if meta != "" {
			var labels struct{ Source, Arm string }
			if err := json.Unmarshal([]byte(meta), &labels); err != nil {
				return nil, fmt.Errorf("attempt task %s/%s compare: %w", r.Goal, r.Task, err)
			}
			r.Source, r.Arm, task.compare = labels.Source, labels.Arm, true
		}
		r.SpecChars = utf8.RuneCountInString(spec)
		tasks[attemptTaskKey{r.Goal, r.Task}] = task
	}
	return tasks, rows.Err()
}

func readAttemptRows(ctx context.Context, tx *sql.Tx, tasks map[attemptTaskKey]attemptTask, until time.Time) ([]AttemptRow, error) {
	rows, err := tx.QueryContext(ctx, attributedRunsSQL("r.*")+"SELECT "+runColumns+",COALESCE(u.input,0),COALESCE(u.cached_input,0),COALESCE(u.output,0) FROM attributed_runs LEFT JOIN "+usageTokensSQL("run_id")+" u ON u.run_id=attributed_runs.id WHERE goal_id NOT IN "+reservedGoals+" ORDER BY goal_id,task_id,attempt,id")
	if err != nil {
		return nil, fmt.Errorf("query attempt runs: %w", err)
	}
	defer rows.Close()
	var ledger []attemptRow
	for rows.Next() {
		var tokens Usage
		run, err := scanRun(rows, &tokens.Input, &tokens.CachedInput, &tokens.Output)
		if err != nil {
			return nil, err
		}
		execution := 1
		newRow := len(ledger) == 0
		if !newRow {
			previous := ledger[len(ledger)-1]
			newRow = !previous.contains(run)
			if !newRow && run.Stage == "prepare" && !previous.onlyInterrupted {
				newRow, execution = true, previous.Execution+1
			}
		}
		if newRow && run.Stage == "grade" {
			continue
		}
		if newRow {
			task := tasks[attemptTaskKey{run.GoalID, run.TaskID}]
			row := attemptRow{AttemptRow: task.row, compare: task.compare, onlyInterrupted: true}
			row.Attempt, row.Execution, row.Models, row.Outcome = run.Attempt, execution, []string{}, "interrupted"
			ledger = append(ledger, row)
		}
		if err := ledger[len(ledger)-1].addRun(run, tokens, until); err != nil {
			return nil, err
		}
	}
	return finishAttemptRows(ledger, tasks), rows.Err()
}

func finishAttemptRows(ledger []attemptRow, tasks map[attemptTaskKey]attemptTask) []AttemptRow {
	result := make([]AttemptRow, 0, len(ledger))
	for i, row := range ledger {
		task := tasks[attemptTaskKey{row.Goal, row.Task}]
		last := i+1 == len(ledger) || !ledger[i+1].contains(Run{GoalID: row.Goal, TaskID: row.Task, Attempt: row.Attempt})
		row.Finished = !(last && task.attempt == row.Attempt && (task.status == "running" || task.status == "paused" || task.status == "ready" || task.status == "pending"))
		if !row.Finished && task.status != "pending" && row.Outcome == "interrupted" {
			row.Outcome = "open"
		}
		if row.compare && row.lastReview == "succeeded" {
			row.Outcome = "passed"
		}
		result = append(result, row.AttemptRow)
	}
	return result
}

func (r AttemptRow) contains(run Run) bool {
	return r.Goal == run.GoalID && r.Task == run.TaskID && r.Attempt == run.Attempt
}

func (r *attemptRow) addRun(run Run, tokens Usage, until time.Time) error {
	if run.Stage == "grade" {
		return r.addGrade(run, tokens)
	}
	if run.ParentRun != 0 {
		return r.addChild(run, tokens)
	}
	if run.Status != "interrupted" {
		r.onlyInterrupted = false
	}
	if run.Failure == "needs_input" {
		r.Questions++
	}
	if r.FirstRun.IsZero() || run.StartedAt.Before(r.FirstRun) {
		r.FirstRun = run.StartedAt
	}
	end := run.FinishedAt
	if end.IsZero() {
		end = until
	}
	if end.After(r.LastRun) {
		r.LastRun = end
	}
	minutes := end.Sub(run.StartedAt).Minutes()
	usage := &r.Other
	switch run.Stage {
	case "implement":
		usage = &r.Implement
		r.ImplementMin += minutes
		r.Rounds = max(r.Rounds, run.Round)
		if run.Model != "" && !slices.Contains(r.Models, run.Model) {
			r.Models = append(r.Models, run.Model)
		}
	case "review":
		usage = &r.Review
		r.ReviewMin += minutes
		if run.Failure == "review_rejected" {
			r.Rejected++
		}
	case "gate":
		r.GateMin += minutes
	}
	usage.Input += tokens.Input
	usage.CachedInput += tokens.CachedInput
	usage.Output += tokens.Output
	return r.addRunOutcome(run)
}

func (r *attemptRow) addChild(run Run, tokens Usage) error {
	usage := &r.Implement
	if run.Stage == "advisor" {
		usage = &r.Review
	}
	if run.Stage == "implement" {
		r.Lanes++
	} else if run.Stage == "review" {
		usage = &r.Review
		var result struct {
			Prior []struct {
				Resolved bool `json:"resolved"`
			} `json:"prior"`
		}
		if run.Result != "" {
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return fmt.Errorf("attempt child run %d result: %w", run.ID, err)
			}
		}
		r.CauseFixed += len(result.Prior)
		for _, prior := range result.Prior {
			if !prior.Resolved {
				r.CauseUnresolved++
			}
		}
	}
	usage.Input += tokens.Input
	usage.CachedInput += tokens.CachedInput
	usage.Output += tokens.Output
	return nil
}

func (r *attemptRow) addGrade(run Run, tokens Usage) error {
	r.Grade.Input += tokens.Input
	r.Grade.CachedInput += tokens.CachedInput
	r.Grade.Output += tokens.Output
	if run.Status != "succeeded" {
		return nil
	}
	var result struct {
		Verdict  string `json:"verdict"`
		Lines    *int   `json:"lines"`
		Findings []struct {
			Severity string `json:"severity"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		return fmt.Errorf("attempt grade run %d result: %w", run.ID, err)
	}
	r.GradeVerdict, r.GradeLines, r.GradeBlocking = result.Verdict, result.Lines, 0
	for _, finding := range result.Findings {
		if finding.Severity == "blocking" {
			r.GradeBlocking++
		}
	}
	return nil
}

func (r *attemptRow) addRunOutcome(run Run) error {
	var result struct {
		Verdict  string            `json:"verdict"`
		Findings []json.RawMessage `json:"findings"`
	}
	if (run.Stage == "review" || run.Stage == "goal_review") && run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			return fmt.Errorf("attempt run %d result: %w", run.ID, err)
		}
	}
	if run.Stage == "review" {
		if r.compare {
			r.lastReview = run.Status
		}
		r.Findings += len(result.Findings)
	}
	if run.Status == "succeeded" && (run.Stage == "merge" || run.Stage == "goal_review" && result.Verdict == "pass") {
		r.Outcome = "merged"
	} else if r.Outcome != "merged" && run.Status == "failed" {
		r.Outcome = string(run.Failure)
	}
	return nil
}
