package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Input includes CachedInput, which counts tokens read from the cache.
type Usage struct{ Input, Output, CachedInput int }

type UsageRow struct {
	ID                                  string
	Runs, Failed, Input, Cached, Output int
}

type Run struct {
	ID, ParentRun                                       int64
	GoalID, TaskID                                      string
	Attempt, Round                                      int
	Stage, Status                                       string
	Failure                                             graph.Failure
	StartedAt, FinishedAt                               time.Time
	Worktree, BaseCommit, CandidateCommit, MergedCommit string
	Usage                                               Usage
	Result, Progress, Model                             string
}

func (s *Store) StartRun(ctx context.Context, run Run) (int64, error) {
	if run.ID != 0 || run.Failure != "" || !run.FinishedAt.IsZero() || run.Result != "" || run.Progress != "" || run.Model != "" || run.Usage != (Usage{}) {
		return 0, fmt.Errorf("start run requires empty output fields")
	}
	if run.Status != "" && run.Status != "running" {
		return 0, fmt.Errorf("start run requires running status")
	}
	if err := checkRunStage(run); err != nil {
		return 0, err
	}
	if run.StartedAt.IsZero() {
		return 0, fmt.Errorf("start run requires a nonzero start time")
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at,worktree,base_commit,candidate_commit,merged_commit,parent_run)
		VALUES(?,?,?,?,?,'running',?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,0))`, run.GoalID, run.TaskID, run.Attempt, run.Round, run.Stage, timestamp(run.StartedAt), run.Worktree, run.BaseCommit, run.CandidateCommit, run.MergedCommit, run.ParentRun)
	if err != nil {
		return 0, fmt.Errorf("start run: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read run id: %w", err)
	}
	return id, nil
}

func checkRunStage(run Run) error {
	if run.Stage == "goal_review" {
		return fmt.Errorf("Goal review requires StartGoalReviewRun to pin design")
	}
	if run.Stage == "advisor" {
		return fmt.Errorf("advisor requires StartAdvisor to pin source")
	}
	if run.Attempt < 0 || (run.Attempt == 0 && !map[string]bool{"maestro": true, "brief": true, "watch": true, "curate": true, "design": true, "retro": true, "design_review": true, "check": true, "wiki": true}[run.Stage]) || run.Round < 0 {
		return fmt.Errorf("start run requires positive attempt (maestro, brief, watch, curate, design, retro, design_review, check and wiki may use zero) and nonnegative round")
	}
	return nil
}

func (s *Store) SetRunProgress(ctx context.Context, id int64, progress string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE runs SET progress=? WHERE id=? AND status='running'", progress, id); err != nil {
		return fmt.Errorf("set run progress: %w", err)
	}
	return nil
}

func (s *Store) FinishRun(ctx context.Context, id int64, status string, failure graph.Failure, result string, usage Usage, finishedAt time.Time) (err error) {
	if err := checkRunFinish(status, failure, usage); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin run finish: %w", err)
	}
	defer rollback(tx, &err)
	if err = finishRun(ctx, tx, id, status, failure, result, usage, finishedAt); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit run finish: %w", err)
	}
	return nil
}

func finishRun(ctx context.Context, tx *sql.Tx, id int64, status string, failure graph.Failure, result string, usage Usage, finishedAt time.Time) (err error) {
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM runs WHERE id=?", id).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("finish run %d: %w", id, ErrRunNotFound)
		}
		return fmt.Errorf("read run %d status: %w", id, err)
	}
	if current != "running" {
		return fmt.Errorf("finish run %d: %w", id, ErrRunAlreadyFinished)
	}
	res, err := tx.ExecContext(ctx, `UPDATE runs SET status=?,failure=NULLIF(?,''),result=NULLIF(?,''),input_tokens=?,output_tokens=?,cached_input_tokens=?,finished_at=?,model=`+runModelSQL+` WHERE id=? AND status='running'`, status, failure, result, usage.Input, usage.Output, usage.CachedInput, timestamp(finishedAt), id)
	return affected(res, err, "finish open run")
}

// AddRunUsage accounts for round refresh requests after the implement run closes.
func (s *Store) AddRunUsage(ctx context.Context, id int64, usage Usage) error {
	if usage.Input < 0 || usage.Output < 0 || usage.CachedInput < 0 {
		return fmt.Errorf("run usage must not be negative")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE runs SET input_tokens=input_tokens+?,output_tokens=output_tokens+?,cached_input_tokens=cached_input_tokens+?
		WHERE id=? AND status IN ('succeeded','failed','interrupted')`, usage.Input, usage.Output, usage.CachedInput, id)
	return affected(res, err, "add finished run usage")
}

func checkRunFinish(status string, failure graph.Failure, usage Usage) error {
	if usage.Input < 0 || usage.Output < 0 || usage.CachedInput < 0 {
		return fmt.Errorf("run usage must not be negative")
	}
	switch status {
	case "succeeded":
		if failure != "" {
			return fmt.Errorf("successful run cannot have failure")
		}
	case "interrupted":
		if failure != graph.Interrupted {
			return fmt.Errorf("interrupted run requires interrupted failure")
		}
	case "failed":
		switch failure {
		case graph.ContextOverflow, graph.LineBudgetExceeded, graph.NoSubmit, graph.EmptyCandidate, graph.GateFailed, graph.ReviewRejected, graph.MergeConflict, graph.ConflictUnresolved, graph.MergedGateFailed, graph.MergeRaced, graph.BudgetExhausted, graph.CompactionFailed, graph.NoProgress, graph.ProviderUnavailable, graph.ProviderRejected, graph.ToolDenied, graph.Interrupted, graph.InternalError, "release_failed":
		default:
			return fmt.Errorf("unknown run failure: %q", failure)
		}
	default:
		return fmt.Errorf("invalid terminal run status: %q", status)
	}
	return nil
}

// The last response with a model is authoritative, including compaction and fallback; a request cannot identify the model that answered.
const runModelSQL = `COALESCE((SELECT COALESCE(json_extract(payload,'$.Provider'),'') || '/' || json_extract(payload,'$.Model')
 FROM events WHERE run_id = runs.id AND kind = 'model_response'
 AND json_extract(payload,'$.Model') IS NOT NULL AND json_extract(payload,'$.Model') <> ''
 ORDER BY seq DESC LIMIT 1), '')`

const runColumns = `id,goal_id,task_id,attempt,round,stage,status,COALESCE(failure,''),started_at,COALESCE(finished_at,''),
	COALESCE(worktree,''),COALESCE(base_commit,''),COALESCE(candidate_commit,''),COALESCE(merged_commit,''),input_tokens,output_tokens,cached_input_tokens,COALESCE(result,''),COALESCE(progress,''),model,COALESCE(parent_run,0)`

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var run Run
	var started, finished string
	err := row.Scan(&run.ID, &run.GoalID, &run.TaskID, &run.Attempt, &run.Round, &run.Stage, &run.Status, &run.Failure, &started, &finished, &run.Worktree, &run.BaseCommit, &run.CandidateCommit, &run.MergedCommit, &run.Usage.Input, &run.Usage.Output, &run.Usage.CachedInput, &run.Result, &run.Progress, &run.Model, &run.ParentRun)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return run, fmt.Errorf("read run: %w", ErrRunNotFound)
		}
		return run, fmt.Errorf("read run: %w", err)
	}
	if run.StartedAt, err = time.Parse(time.RFC3339, started); err != nil {
		return run, fmt.Errorf("read run start: %w", err)
	}
	if finished != "" {
		if run.FinishedAt, err = time.Parse(time.RFC3339, finished); err != nil {
			return run, fmt.Errorf("read run finish: %w", err)
		}
	}
	return run, nil
}

func (s *Store) OpenRuns(ctx context.Context, ref graph.TaskRef) ([]Run, error) {
	return s.runs(ctx, "goal_id=? AND task_id=? AND status='running'", ref.GoalID, ref.ID)
}

func (s *Store) Runs(ctx context.Context, ref graph.TaskRef, attempt *int) ([]Run, error) {
	if attempt == nil {
		return s.runs(ctx, "goal_id=? AND task_id=?", ref.GoalID, ref.ID)
	}
	// Actions attach to the Task's latest run, which may have another attempt number.
	runs, err := s.runs(ctx, `goal_id=?1 AND task_id=?2 AND attempt=?3
		AND id>COALESCE((SELECT MAX(r.id) FROM runs r JOIN events e ON e.run_id=r.id AND e.kind='note'
		WHERE r.goal_id=?1 AND r.task_id=?2
		AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.operator_action.action') END IN ('retry','reopen')),0)`, ref.GoalID, ref.ID, *attempt)
	if err != nil {
		return nil, err
	}
	start, onlyInterrupted := 0, true
	for i, run := range runs {
		if run.Stage == "grade" {
			continue
		}
		if run.Stage == "prepare" && !onlyInterrupted {
			start, onlyInterrupted = i, true
		}
		if run.Status != "interrupted" {
			onlyInterrupted = false
		}
	}
	return runs[start:], nil
}

func (s *Store) runs(ctx context.Context, where string, args ...any) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+runColumns+" FROM runs WHERE "+where+" ORDER BY id", args...)
	if err != nil {
		return nil, fmt.Errorf("query runs: %w", err)
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// SQLite materializes the CTE, so callers name only the columns they read.
func attributedRunsSQL(columns string) string {
	return runAttributionSQL(`WITH RECURSIVE `, columns, `SELECT r.id,r.goal_id,r.task_id,r.id
 FROM runs r LEFT JOIN runs p ON p.id=r.parent_run WHERE p.id IS NULL`)
}

func scopedRunsSQL(columns, task string) string {
	return runAttributionSQL(`WITH RECURSIVE target_task AS MATERIALIZED (`+task+`), `, columns,
		`SELECT r.id,r.goal_id,r.task_id,r.id FROM target_task t
 CROSS JOIN runs r ON r.goal_id=t.goal_id AND r.task_id=t.task_id
 LEFT JOIN runs p ON p.id=r.parent_run WHERE p.id IS NULL`)
}

func runAttributionSQL(prefix, columns, roots string) string {
	return prefix + `run_owners(id,goal_id,task_id,owner_id) AS (` + roots + `
 UNION ALL
 SELECT r.id,p.goal_id,p.task_id,p.owner_id FROM run_owners p CROSS JOIN runs r ON r.parent_run=p.id
 ), attributed_runs AS (
 SELECT p.goal_id,p.task_id, ` + columns + `
 FROM run_owners p CROSS JOIN runs r ON r.id=p.id
 ) `
}

// Child goal/task columns identify their reserved storage, not the owning Task.
func runTaskSQL(id string) string {
	return `WITH RECURSIVE ancestors AS (
 SELECT id,goal_id,task_id,parent_run FROM runs WHERE id=` + id + `
 UNION ALL
 SELECT r.id,r.goal_id,r.task_id,r.parent_run FROM ancestors a CROSS JOIN runs r ON r.id=a.parent_run
 ) SELECT goal_id,task_id FROM ancestors a WHERE NOT EXISTS(SELECT 1 FROM runs p WHERE p.id=a.parent_run)`
}

// Tokens are the model calls recorded under a Goal or Task; judge calls are reported apart.
func usageTokensSQL(keys string) string {
	return `(SELECT ` + keys + `,COALESCE(SUM(input),0) AS input,COALESCE(SUM(cached_input),0) AS cached_input,
 COALESCE(SUM(output),0) AS output FROM usage WHERE kind<>'judge' GROUP BY ` + keys + `)`
}

// Run roots own a Goal's run and failure counts, so a lane or advisor child is not one.
func usageRunsSQL(keys string) string {
	return `(SELECT ` + keys + `,COUNT(*) AS runs,COALESCE(SUM(status='failed'),0) AS failed
 FROM runs WHERE parent_run IS NULL GROUP BY ` + keys + `)`
}

func (s *Store) Usage(ctx context.Context, goal string) ([]UsageRow, error) {
	query := `SELECT g.id,COALESCE(r.runs,0),COALESCE(r.failed,0),COALESCE(u.input,0),COALESCE(u.cached_input,0),COALESCE(u.output,0)
		FROM goals g
		LEFT JOIN ` + usageRunsSQL("goal_id") + ` r ON r.goal_id=g.id
		LEFT JOIN ` + usageTokensSQL("goal_id") + ` u ON u.goal_id=g.id
		WHERE g.id NOT IN ` + reservedGoals + ` OR COALESCE(r.runs,0)>0 ORDER BY g.id`
	var args []any
	if goal != "" {
		var exists bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM goals WHERE id=?)", goal).Scan(&exists); err != nil {
			return nil, fmt.Errorf("find usage goal: %w", err)
		}
		if !exists {
			return nil, fmt.Errorf("goal %q not found", goal)
		}
		query = `SELECT t.id,COALESCE(r.runs,0),COALESCE(r.failed,0),COALESCE(u.input,0),COALESCE(u.cached_input,0),COALESCE(u.output,0)
			FROM tasks t
			LEFT JOIN ` + usageRunsSQL("goal_id,task_id") + ` r ON r.goal_id=t.goal_id AND r.task_id=t.id
			LEFT JOIN ` + usageTokensSQL("goal_id,task_id") + ` u ON u.goal_id=t.goal_id AND u.task_id=t.id
			WHERE t.goal_id=? ORDER BY t.id`
		args = append(args, goal)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query usage: %w", err)
	}
	defer rows.Close()
	var totals []UsageRow
	for rows.Next() {
		var row UsageRow
		if err := rows.Scan(&row.ID, &row.Runs, &row.Failed, &row.Input, &row.Cached, &row.Output); err != nil {
			return nil, fmt.Errorf("read usage: %w", err)
		}
		totals = append(totals, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read usage rows: %w", err)
	}
	return totals, nil
}

func (s *Store) LastRun(ctx context.Context, ref graph.TaskRef, stage string) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE goal_id=? AND task_id=? AND stage=? ORDER BY id DESC LIMIT 1", ref.GoalID, ref.ID, stage))
}
