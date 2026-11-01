package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// A judge call is one usage row; purpose is the stage.
type JudgeCall struct {
	At                      time.Time
	Purpose, GoalID, TaskID string
	Provider, Model, Status string
	RunID, Input, Output    int64
	EstimatedUSD            *float64
}

type usageRow struct {
	At                time.Time
	Kind              string
	Run, OwnerRun     sql.NullInt64
	Goal, Task, Stage string
	Provider          *string
	Account           *string
	Model             *string
	Effort            *string
	Tier              *string
	Status            *string
	Tokens            usageTokens
	CacheResult       *string
	CacheKept         bool
	PrevInput         sql.NullInt64
	EstimatedUSD      *float64
}

type usageTokens struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h *int
	Known                                                  usageFields
}

// Observed fields are the ones the provider reported; the rest stay NULL.
type usageFields struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h bool
}

type usageCache struct {
	Result         string
	PrevInput      *int
	PrevInputKnown bool
	Kept           bool
}

type usageAttempt struct {
	Provider, Model, Account string
	Usage                    usageTokens
}

type usageRecord struct {
	Provider, Model, Account, Effort, ServiceTier, Status string
	Refresh                                               bool
	Usage                                                 usageTokens
	Cache                                                 usageCache
	Tried                                                 []usageAttempt `json:"Tried"`
	NoteTried                                             []usageAttempt `json:"provider_tried"`
}

type usageExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type usageQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type usageOwner struct {
	root              sql.NullInt64
	goal, task, stage string
}

// usageOwnerSQL follows parent runs once to the root that owns the Task.
const usageOwnerSQL = `WITH RECURSIVE chain AS (
 SELECT id,goal_id,task_id,parent_run,stage FROM runs WHERE id=?1
 UNION ALL
 SELECT r.id,r.goal_id,r.task_id,r.parent_run,r.stage FROM chain c JOIN runs r ON r.id=c.parent_run)
 SELECT c.id,c.goal_id,c.task_id,(SELECT stage FROM chain WHERE id=?1) FROM chain c WHERE c.parent_run IS NULL`

func usageOwnerOf(ctx context.Context, q usageQuerier, runID int64) (usageOwner, error) {
	owner := usageOwner{root: sql.NullInt64{Int64: runID, Valid: true}}
	err := q.QueryRowContext(ctx, usageOwnerSQL, runID).Scan(&owner.root.Int64, &owner.goal, &owner.task, &owner.stage)
	if err != nil {
		return owner, fmt.Errorf("read usage run owner %d: %w", runID, err)
	}
	return owner, nil
}

// Model responses and provider-tried notes each add their own rows. The event stays the log's
// record; a payload that does not decode as a response adds no row.
func appendEventUsage(ctx context.Context, tx *sql.Tx, runID int64, kind, payload string, at time.Time) error {
	responded := kind == "model_response"
	if !responded && (kind != "note" || !strings.Contains(payload, `"provider_tried"`)) {
		return nil
	}
	var record usageRecord
	if json.Unmarshal([]byte(payload), &record) != nil {
		return nil
	}
	owner, err := usageOwnerOf(ctx, tx, runID)
	if err != nil {
		return err
	}
	run := sql.NullInt64{Int64: runID, Valid: true}
	for _, row := range record.rows(responded) {
		row.At, row.Run, row.OwnerRun = at, run, owner.root
		row.Goal, row.Task, row.Stage = owner.goal, owner.task, owner.stage
		if err := insertUsage(ctx, tx, row); err != nil {
			return err
		}
	}
	return nil
}

func (r usageRecord) rows(responded bool) []usageRow {
	var rows []usageRow
	if responded {
		kind := "response"
		if r.Refresh {
			kind = "refresh"
		}
		rows = append(rows, usageRow{Kind: kind, Provider: text(r.Provider), Account: text(r.Account), Model: text(r.Model),
			Effort: text(r.Effort), Tier: text(r.ServiceTier), Status: text(r.Status), Tokens: r.Usage,
			CacheResult: text(r.Cache.Result), CacheKept: r.Cache.Kept, PrevInput: known(r.Cache.PrevInput, r.Cache.PrevInputKnown)})
	}
	for _, tried := range [][]usageAttempt{r.Tried, r.NoteTried} {
		for _, attempt := range tried {
			rows = append(rows, usageRow{Kind: "tried", Provider: text(attempt.Provider),
				Account: text(attempt.Account), Model: text(attempt.Model), Tokens: attempt.Usage})
		}
	}
	return rows
}

func (s *Store) AddJudgeCall(ctx context.Context, call JudgeCall) error {
	input, output := int(call.Input), int(call.Output)
	row := usageRow{At: call.At, Kind: "judge", Goal: call.GoalID, Task: call.TaskID, Stage: call.Purpose,
		Provider: text(call.Provider), Model: text(call.Model), Status: text(call.Status), EstimatedUSD: call.EstimatedUSD,
		Tokens: usageTokens{Input: &input, Output: &output, Known: usageFields{Input: true, Output: true}}}
	if call.RunID != 0 {
		owner, err := usageOwnerOf(ctx, s.db, call.RunID)
		if err != nil {
			return err
		}
		row.Run, row.OwnerRun = sql.NullInt64{Int64: call.RunID, Valid: true}, owner.root
	}
	return insertUsage(ctx, s.db, row)
}

func insertUsage(ctx context.Context, db usageExecer, row usageRow) error {
	_, err := db.ExecContext(ctx, `INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage,
	 provider,account,model,effort,tier,status,input,cached_input,output,cache_write_5m,cache_write_1h,
	 cache_result,cache_kept,prev_input,estimated_usd) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		timestamp(row.At), row.Kind, row.Run, row.OwnerRun, row.Goal, row.Task, row.Stage,
		row.Provider, row.Account, row.Model, row.Effort, row.Tier, row.Status,
		known(row.Tokens.Input, row.Tokens.Known.Input), known(row.Tokens.CachedInput, row.Tokens.Known.CachedInput),
		known(row.Tokens.Output, row.Tokens.Known.Output), known(row.Tokens.CacheWrite5m, row.Tokens.Known.CacheWrite5m),
		known(row.Tokens.CacheWrite1h, row.Tokens.Known.CacheWrite1h), row.CacheResult, row.CacheKept, row.PrevInput, row.EstimatedUSD)
	if err != nil {
		return fmt.Errorf("add usage row: %w", err)
	}
	return nil
}

func known(value *int, observed bool) sql.NullInt64 {
	if value == nil || !observed {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*value), Valid: true}
}

func text(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
