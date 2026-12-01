package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Input includes CachedInput, which counts tokens read from the cache.
type Usage struct{ Input, Output, CachedInput int }

// Unknown costs (NULL) contribute nothing; every recorded estimate for the Goal counts.
func (s *Store) GoalSpendUSD(ctx context.Context, goalID string) (float64, error) {
	var spend float64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(estimated_usd),0) FROM usage WHERE goal_id=?`, goalID).Scan(&spend)
	return spend, err
}

// Applied splits remain charged to the Goal even when their prerequisite Tasks finish.
func (s *Store) GoalSplitUsage(ctx context.Context, goalID string, sourceID int64) (int, bool, error) {
	var count int
	var applied bool
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(MAX(a.run_id=?),0) FROM attempt_advice a JOIN runs r ON r.id=a.run_id
 WHERE r.goal_id=? AND a.applied_verdict='split'`, sourceID, goalID).Scan(&count, &applied)
	return count, applied, err
}

func (s *Store) StopTaskForSplitLimit(ctx context.Context, ref graph.TaskRef, sourceID, generation int64, reason string, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	request := ExecutionRequest{Scope: "task", Action: "stop", Target: ref.GoalID + "/" + ref.ID, ExpectedGeneration: generation}
	if _, err = executionSelectionTx(ctx, tx, request, true); err != nil {
		return err
	}
	if err = appendNote(ctx, tx, sourceID, map[string]any{"failure_choice": map[string]any{
		"choice": "split_limit_reached", "failure": reason,
	}}, at); err != nil {
		return err
	}
	return tx.Commit()
}

// Persist the explanation with deselection, including when no Task run exists yet.
// A plain engine instruction must not answer an outstanding human question.
func (s *Store) StopGoalForBudget(ctx context.Context, ref graph.TaskRef, generation int64, reason string, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	request := ExecutionRequest{Scope: "goal", Action: "stop", Target: ref.GoalID, ExpectedGeneration: generation}
	if _, err = executionSelectionTx(ctx, tx, request, true); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at)
 VALUES(?,?,'tell',?,?)`, ref.GoalID, ref.ID, reason, timestamp(at)); err != nil {
		return err
	}
	return tx.Commit()
}

type UsageRow struct {
	ID                                  string
	Runs, Failed, Input, Cached, Output int
}

// One judge or embedding request is one usage row; purpose is the stage.
type JudgeCall struct {
	At                                               time.Time
	Purpose, GoalID, TaskID, Provider, Model, Status string
	RunID                                            int64
	Input, Output                                    *int64
	EstimatedUSD                                     *float64
}

// A run's usage belongs to the root run owning its Task, so every row follows that chain. An
// absent run leaves both run columns NULL.
const usageOwnerCTE = `WITH RECURSIVE chain AS (SELECT id,goal_id,task_id,parent_run,stage FROM runs WHERE id=COALESCE(?1,0)
 UNION ALL SELECT r.id,r.goal_id,r.task_id,r.parent_run,r.stage FROM chain c JOIN runs r ON r.id=c.parent_run),
 owner AS (SELECT id,goal_id,task_id,(SELECT stage FROM chain WHERE id=COALESCE(?1,0)) AS stage FROM chain WHERE parent_run IS NULL)`

// A model response and each provider it tried are their own rows. A response must be a JSON
// object; a note counts only by its provider_tried list. Empty text and any count the provider
// did not report (Known false or absent) stay NULL.
const insertEventUsageSQL = usageOwnerCTE + `,
 bodies AS (
  SELECT ?4 AS body, 0 AS position FROM (SELECT 1)
  WHERE ?3='model_response' AND CASE WHEN json_valid(?4) THEN json_type(?4)='object' ELSE 0 END
  UNION ALL
  SELECT j.value, j.key+1 FROM json_each(CASE WHEN ?3='model_response' THEN
   CASE WHEN json_valid(?4) THEN CASE WHEN json_type(?4,'$.Tried')='array' THEN json_extract(?4,'$.Tried') ELSE '[]' END ELSE '[]' END
   ELSE '[]' END) j
  UNION ALL
  SELECT j.value, j.key+1 FROM json_each(CASE WHEN ?3='note' THEN
   CASE WHEN json_valid(?4) THEN CASE WHEN json_type(?4,'$.provider_tried')='array' THEN json_extract(?4,'$.provider_tried') ELSE '[]' END ELSE '[]' END
   ELSE '[]' END) j
 )
INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,status,input,cached_input,
 output,cache_write_5m,cache_write_1h,cache_result,prev_input,estimated_usd)
SELECT ?2,CASE WHEN position>0 THEN 'tried' ELSE 'response' END,
 NULLIF(?1,0),owner.id,owner.goal_id,owner.task_id,owner.stage,
 NULLIF(json_extract(body,'$.Provider'),''),NULLIF(json_extract(body,'$.Account'),''),NULLIF(json_extract(body,'$.Model'),''),
 NULLIF(json_extract(body,'$.Effort'),''),NULLIF(json_extract(body,'$.ServiceTier'),''),NULLIF(json_extract(body,'$.Status'),''),
 CASE WHEN json_extract(body,'$.Usage.Known.Input') THEN json_extract(body,'$.Usage.Input') END,
 CASE WHEN json_extract(body,'$.Usage.Known.CachedInput') THEN json_extract(body,'$.Usage.CachedInput') END,
 CASE WHEN json_extract(body,'$.Usage.Known.Output') THEN json_extract(body,'$.Usage.Output') END,
 CASE WHEN json_extract(body,'$.Usage.Known.CacheWrite5m') THEN json_extract(body,'$.Usage.CacheWrite5m') END,
 CASE WHEN json_extract(body,'$.Usage.Known.CacheWrite1h') THEN json_extract(body,'$.Usage.CacheWrite1h') END,
 NULLIF(json_extract(body,'$.Cache.Result'),''),
 CASE WHEN json_extract(body,'$.Cache.PrevInputKnown') THEN json_extract(body,'$.Cache.PrevInput') END,NULL
FROM bodies LEFT JOIN owner ON 1`

const insertJudgeUsageSQL = usageOwnerCTE + `
INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,status,input,cached_input,
 output,cache_write_5m,cache_write_1h,cache_result,prev_input,estimated_usd)
SELECT ?2,'judge',NULLIF(?1,0),owner.id,COALESCE(NULLIF(?3,''),owner.goal_id),COALESCE(NULLIF(?4,''),owner.task_id),?5,NULLIF(?6,''),NULL,NULLIF(?7,''),NULL,NULL,NULLIF(?8,''),?9,NULL,?10,NULL,NULL,NULL,NULL,?11
FROM (SELECT 1) LEFT JOIN owner ON 1`

// The event and the usage rows it implies share one transaction.
func appendEventUsage(ctx context.Context, tx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, runID int64, kind, payload string, at time.Time) error {
	if _, err := tx.ExecContext(ctx, insertEventUsageSQL, runID, timestamp(at), kind, payload); err != nil {
		return fmt.Errorf("add %s usage rows: %w", kind, err)
	}
	return nil
}

func (s *Store) AddJudgeCall(ctx context.Context, call JudgeCall) error {
	if _, err := s.db.ExecContext(ctx, insertJudgeUsageSQL, call.RunID, timestamp(call.At), call.GoalID, call.TaskID,
		call.Purpose, call.Provider, call.Model, call.Status, call.Input, call.Output, call.EstimatedUSD); err != nil {
		return fmt.Errorf("add judge usage row: %w", err)
	}
	return nil
}

func (s *Store) RunTokens(ctx context.Context, ref graph.TaskRef) (map[int64]Usage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT run_id,COALESCE(SUM(input),0),COALESCE(SUM(cached_input),0),COALESCE(SUM(output),0)
	 FROM usage WHERE kind<>'judge' AND run_id IN (SELECT id FROM runs WHERE goal_id=? AND task_id=?) GROUP BY run_id`, ref.GoalID, ref.ID)
	if err != nil {
		return nil, fmt.Errorf("query run tokens: %w", err)
	}
	defer rows.Close()
	tokens := map[int64]Usage{}
	for rows.Next() {
		var id int64
		var u Usage
		if err := rows.Scan(&id, &u.Input, &u.CachedInput, &u.Output); err != nil {
			return nil, fmt.Errorf("read run tokens: %w", err)
		}
		tokens[id] = u
	}
	return tokens, rows.Err()
}

// Tokens are the model calls recorded under a Goal or Task; judge calls are reported apart.
func usageTokensSQL(keys string) string {
	return `(SELECT ` + keys + `,COALESCE(SUM(input),0) AS input,COALESCE(SUM(cached_input),0) AS cached_input,
 COALESCE(SUM(output),0) AS output FROM usage WHERE kind<>'judge' GROUP BY ` + keys + `)`
}

// Run roots own a Goal's run and failure counts, so a lane or advisor child is not one.
// A stage a human stopped is not a failure; it only leaves the failed sum.
func usageRunsSQL(keys string) string {
	return `(SELECT ` + keys + `,COUNT(*) AS runs,COALESCE(SUM(status='failed' AND COALESCE(failure,'')<>'stopped_check'),0) AS failed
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

// ChatUsageRow preserves unknown token counts separately from provider-reported zeroes.
type ChatUsageRow struct {
	TurnID                                      int64
	Kind, CreatedAt, State, Models              string
	Requests, Input, Cached, CacheWrite, Output sql.NullInt64
}

const chatUsageSQL = `WITH RECURSIVE
 turns AS (SELECT id,kind,created_at,answer,error,run_id FROM design_turns WHERE chat_id=?1),
 turn_runs(turn_id,run_id) AS (
  SELECT id,run_id FROM turns WHERE run_id IS NOT NULL
  UNION
  SELECT r.turn_id,json_extract(e.payload,'$.turn_prior_run') FROM turn_runs r
  JOIN events e INDEXED BY events_run_kind ON e.run_id=r.run_id AND e.kind='note'
  WHERE json_type(e.payload,'$.turn_prior_run')='integer'),
 calls AS MATERIALIZED (
  SELECT r.turn_id,u.* FROM turn_runs r JOIN usage u INDEXED BY usage_run ON u.run_id=r.run_id),
 totals AS (
  SELECT CASE WHEN kind='judge' THEN 0 ELSE turn_id END AS turn_id,
   GROUP_CONCAT(DISTINCT COALESCE(provider||'/','')||COALESCE(model,'')) AS models,
   COUNT(*) AS requests,SUM(input) AS input,SUM(cached_input) AS cached,
   SUM(CASE WHEN cache_write_5m IS NOT NULL OR cache_write_1h IS NOT NULL
    THEN COALESCE(cache_write_5m,0)+COALESCE(cache_write_1h,0) END) AS cache_write,SUM(output) AS output
  FROM (SELECT * FROM calls ORDER BY provider,model) GROUP BY CASE WHEN kind='judge' THEN 0 ELSE turn_id END),
 report AS (
  SELECT t.id,CASE WHEN t.kind='' THEN 'chat' ELSE t.kind END AS kind,t.created_at,
   CASE WHEN t.answer IS NOT NULL THEN '답함' WHEN t.error=?2 THEN '중단' WHEN t.error<>'' THEN '실패'
    WHEN t.run_id IS NOT NULL THEN '중단' ELSE '대기' END AS state,
   COALESCE(u.models,'') AS models,CASE WHEN t.run_id IS NOT NULL THEN COALESCE(u.requests,0) END AS requests,
   u.input,u.cached,u.cache_write,u.output
  FROM turns t LEFT JOIN totals u ON u.turn_id=t.id
  UNION ALL SELECT 0,'judge','','',models,requests,input,cached,cache_write,output FROM totals WHERE turn_id=0)
 SELECT r.* FROM design_chats c LEFT JOIN report r ON 1 WHERE c.id=?1 ORDER BY r.id=0,r.id`

// ChatUsage follows only durable turn/run replacement links, never conversation restoration notes.
func (s *Store) ChatUsage(ctx context.Context, chat int64) ([]ChatUsageRow, error) {
	rows, err := s.db.QueryContext(ctx, chatUsageSQL, chat, DesignTurnStopped)
	if err != nil {
		return nil, fmt.Errorf("query chat usage: %w", err)
	}
	defer rows.Close()
	var report []ChatUsageRow
	found := false
	for rows.Next() {
		found = true
		var id sql.NullInt64
		var kind, at, state, models sql.NullString
		var row ChatUsageRow
		if err := rows.Scan(&id, &kind, &at, &state, &models, &row.Requests, &row.Input, &row.Cached, &row.CacheWrite, &row.Output); err != nil {
			return nil, fmt.Errorf("read chat usage: %w", err)
		}
		if id.Valid {
			row.TurnID, row.Kind, row.CreatedAt, row.State, row.Models = id.Int64, kind.String, at.String, state.String, models.String
			report = append(report, row)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read chat usage rows: %w", err)
	}
	if !found {
		return nil, sql.ErrNoRows
	}
	return report, nil
}

// Requests counts judge and embedding requests; TypeSafe follows the provider column.
type JudgeTotal struct {
	Requests, InputTokens, OutputTokens int64
	TypeSafeInputTokens, TypeSafeRows   int64
}

type JudgeTotals struct{ Today, Month, All JudgeTotal }

func (t *JudgeTotal) add(u JudgeTotal) {
	t.Requests += u.Requests
	t.InputTokens += u.InputTokens
	t.OutputTokens += u.OutputTokens
	t.TypeSafeInputTokens += u.TypeSafeInputTokens
	t.TypeSafeRows += u.TypeSafeRows
}

func (s *Store) JudgeMonthUSD(ctx context.Context, now time.Time) (float64, error) {
	var total float64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(estimated_usd),0) FROM usage WHERE kind='judge' AND at>=?`, now.UTC().Format("2006-01")+"-01T00:00:00Z").Scan(&total); err != nil {
		return 0, fmt.Errorf("sum judge month cost: %w", err)
	}
	return total, nil
}

func (s *Store) JudgeTotals(ctx context.Context, now time.Time) (JudgeTotals, error) {
	day := now.UTC().Format("2006-01-02")
	var totals JudgeTotals
	rows, err := s.db.QueryContext(ctx, `SELECT substr(at,1,10),`+judgeTotalColumns+` FROM usage WHERE kind='judge' GROUP BY substr(at,1,10),provider`)
	if err != nil {
		return totals, fmt.Errorf("sum judge usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var at string
		var u JudgeTotal
		if err := scanJudgeTotal(rows, &at, &u); err != nil {
			return totals, err
		}
		totals.All.add(u)
		if at == day {
			totals.Today.add(u)
		}
		if strings.HasPrefix(at, day[:7]) {
			totals.Month.add(u)
		}
	}
	return totals, rows.Err()
}

const judgeTotalColumns = `COUNT(*),COALESCE(SUM(input),0),COALESCE(SUM(output),0),
 COALESCE(SUM(CASE WHEN provider='typesafe' THEN input END),0),COUNT(CASE WHEN provider='typesafe' THEN 1 END)`

func (s *Store) JudgeUsageBy(ctx context.Context, goal string) (map[string]JudgeTotal, error) {
	query := `SELECT goal_id,` + judgeTotalColumns + ` FROM usage WHERE kind='judge' AND goal_id IS NOT NULL GROUP BY goal_id,provider`
	var args []any
	if goal != "" {
		query = `SELECT task_id,` + judgeTotalColumns + ` FROM usage WHERE kind='judge' AND goal_id=? AND task_id IS NOT NULL GROUP BY task_id,provider`
		args = append(args, goal)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query judge usage: %w", err)
	}
	defer rows.Close()
	totals := map[string]JudgeTotal{}
	for rows.Next() {
		var id string
		var u JudgeTotal
		if err := scanJudgeTotal(rows, &id, &u); err != nil {
			return nil, err
		}
		t := totals[id]
		t.add(u)
		totals[id] = t
	}
	return totals, rows.Err()
}

func scanJudgeTotal(rows *sql.Rows, id *string, u *JudgeTotal) error {
	if err := rows.Scan(id, &u.Requests, &u.InputTokens, &u.OutputTokens, &u.TypeSafeInputTokens, &u.TypeSafeRows); err != nil {
		return fmt.Errorf("read judge usage: %w", err)
	}
	return nil
}
