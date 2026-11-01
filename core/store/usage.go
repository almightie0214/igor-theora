package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// A judge call is one usage row; purpose is the stage.
type JudgeCall struct {
	At                                               time.Time
	Purpose, GoalID, TaskID, Provider, Model, Status string
	RunID, Input, Output                             int64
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
 output,cache_write_5m,cache_write_1h,cache_result,cache_kept,prev_input,estimated_usd)
SELECT ?2,CASE WHEN position>0 THEN 'tried' WHEN json_extract(body,'$.Refresh') THEN 'refresh' ELSE 'response' END,
 NULLIF(?1,0),owner.id,owner.goal_id,owner.task_id,owner.stage,
 NULLIF(json_extract(body,'$.Provider'),''),NULLIF(json_extract(body,'$.Account'),''),NULLIF(json_extract(body,'$.Model'),''),
 NULLIF(json_extract(body,'$.Effort'),''),NULLIF(json_extract(body,'$.ServiceTier'),''),NULLIF(json_extract(body,'$.Status'),''),
 CASE WHEN json_extract(body,'$.Usage.Known.Input') THEN json_extract(body,'$.Usage.Input') END,
 CASE WHEN json_extract(body,'$.Usage.Known.CachedInput') THEN json_extract(body,'$.Usage.CachedInput') END,
 CASE WHEN json_extract(body,'$.Usage.Known.Output') THEN json_extract(body,'$.Usage.Output') END,
 CASE WHEN json_extract(body,'$.Usage.Known.CacheWrite5m') THEN json_extract(body,'$.Usage.CacheWrite5m') END,
 CASE WHEN json_extract(body,'$.Usage.Known.CacheWrite1h') THEN json_extract(body,'$.Usage.CacheWrite1h') END,
 NULLIF(json_extract(body,'$.Cache.Result'),''),CASE WHEN json_extract(body,'$.Cache.Kept') THEN 1 ELSE 0 END,
 CASE WHEN json_extract(body,'$.Cache.PrevInputKnown') THEN json_extract(body,'$.Cache.PrevInput') END,NULL
FROM bodies LEFT JOIN owner ON 1`

const insertJudgeUsageSQL = usageOwnerCTE + `
INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,status,input,cached_input,
 output,cache_write_5m,cache_write_1h,cache_result,cache_kept,prev_input,estimated_usd)
SELECT ?2,'judge',NULLIF(?1,0),owner.id,?3,?4,?5,NULLIF(?6,''),NULL,NULLIF(?7,''),NULL,NULL,NULLIF(?8,''),?9,NULL,?10,NULL,NULL,NULL,0,NULL,?11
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
