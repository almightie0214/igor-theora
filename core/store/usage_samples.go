package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Nil Known denotes an untracked producer, not a set of observed zeroes.
type UsageKnown struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h bool
}

type SampleUsage struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h int64
	Known                                                  *UsageKnown
	CacheWriteTotal                                        *int64
	invalid                                                UsageKnown
}

func (u *SampleUsage) UnmarshalJSON(data []byte) error {
	type plain SampleUsage
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*u = SampleUsage(value)
	if u.Known == nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, field := range []struct {
		name    string
		known   bool
		invalid *bool
	}{
		{"Input", u.Known.Input, &u.invalid.Input},
		{"CachedInput", u.Known.CachedInput, &u.invalid.CachedInput},
		{"Output", u.Known.Output, &u.invalid.Output},
		{"CacheWrite5m", u.Known.CacheWrite5m, &u.invalid.CacheWrite5m},
		{"CacheWrite1h", u.Known.CacheWrite1h, &u.invalid.CacheWrite1h},
	} {
		*field.invalid = field.known && (len(fields[field.name]) == 0 || string(fields[field.name]) == "null")
	}
	return nil
}

// Seq and Position identify a sample within one source: response=0, tried=index+1.
// Source identity is supplied by the caller, never inferred from a database path.
type UsageSample struct {
	Seq            int64       `json:"seq"`
	Position       int         `json:"position"`
	RunID          int64       `json:"run_id"`
	ParentRun      int64       `json:"parent_run"`
	At             time.Time   `json:"at"`
	Goal           string      `json:"goal"`
	Task           string      `json:"task"`
	Stage          string      `json:"stage"`
	Attempt        int         `json:"attempt"`
	Round          int         `json:"round"`
	EventKind      string      `json:"event_kind"`
	RequestKind    string      `json:"request_kind"`
	Provider       *string     `json:"provider"`
	Account        *string     `json:"account"`
	Model          *string     `json:"model"`
	Effort         *string     `json:"effort"`
	ServiceTier    *string     `json:"tier"`
	Status         *string     `json:"status"`
	ErrorCode      *string     `json:"error_code"`
	Usage          SampleUsage `json:"usage"`
	PrevInput      *int64      `json:"prev_input"`
	PrevInputKnown *bool       `json:"prev_input_known"`
}

// Nil time bounds are unbounded; a non-nil bound includes the zero instant.
// A nil through pins the current event maximum; a non-nil through (including zero)
// limits that snapshot. The callback must not use this Store's single connection
// while the read transaction is open.
func (s *Store) UsageSamples(ctx context.Context, from, to *time.Time, through *int64, visit func(UsageSample) error) (upper int64, err error) {
	if from != nil && to != nil && !from.Before(*to) {
		return 0, fmt.Errorf("usage samples: from must be before to")
	}
	if through != nil && *through < 0 {
		return 0, fmt.Errorf("usage samples: negative event bound")
	}
	if visit == nil {
		return 0, fmt.Errorf("usage samples: missing visitor")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM events").Scan(&upper); err != nil {
		return upper, err
	}
	if through != nil {
		upper = min(upper, *through)
	}
	where, args := "seq<=?", []any{upper}
	if from != nil {
		where += " AND at>=?"
		args = append(args, quotaHistoryBound(*from))
	}
	if to != nil {
		where += " AND at<?"
		args = append(args, quotaHistoryBound(*to))
	}
	rows, err := tx.QueryContext(ctx, usageSamplesSQL(where), args...)
	if err != nil {
		return upper, fmt.Errorf("query usage samples: %w", err)
	}
	if err = visitUsageSamples(ctx, rows, visit); err != nil {
		return upper, err
	}
	return upper, tx.Commit()
}

func usageSamplesSQL(where string) string {
	return attributedRunsSQL("r.id,r.parent_run,r.stage,p.owner_id") + `,
 candidates AS MATERIALIZED (
 SELECT seq,run_id,at,kind,payload FROM events
 WHERE kind IN ('model_response','note') AND ` + where + `
 ), samples AS (
 SELECT seq,run_id,at,kind,0 AS position,payload FROM candidates WHERE kind='model_response'
 UNION ALL
 SELECT e.seq,e.run_id,e.at,e.kind,j.key+1,j.value FROM candidates e,
 json_each(CASE WHEN json_type(e.payload,'$.Tried')='array' THEN json_extract(e.payload,'$.Tried') ELSE '[]' END) j
 WHERE e.kind='model_response'
 UNION ALL
 SELECT e.seq,e.run_id,e.at,e.kind,j.key+1,j.value FROM candidates e,
 json_each(CASE WHEN json_type(e.payload,'$.provider_tried')='array' THEN json_extract(e.payload,'$.provider_tried') ELSE '[]' END) j
 WHERE e.kind='note'
 )
 SELECT e.seq,e.position,e.run_id,COALESCE(r.parent_run,0),e.at,r.goal_id,r.task_id,r.stage,
 owner.attempt,owner.round,e.kind,
 CASE WHEN e.position>0 THEN 'tried' WHEN json_extract(e.payload,'$.Refresh') THEN 'refresh' ELSE 'response' END,
 json_object(
 'provider',NULLIF(json_extract(e.payload,'$.Provider'),''),
 'account',NULLIF(json_extract(e.payload,'$.Account'),''),
 'model',NULLIF(json_extract(e.payload,'$.Model'),''),
 'effort',NULLIF(json_extract(e.payload,'$.Effort'),''),
 'tier',NULLIF(json_extract(e.payload,'$.ServiceTier'),''),
 'status',NULLIF(json_extract(e.payload,'$.Status'),''),
 'error_code',NULLIF(json_extract(e.payload,'$.ErrorCode'),''),
 'usage',json_object(
 'Input',json_extract(e.payload,'$.Usage.Input'),
 'CachedInput',json_extract(e.payload,'$.Usage.CachedInput'),
 'Output',json_extract(e.payload,'$.Usage.Output'),
 'CacheWrite5m',json_extract(e.payload,'$.Usage.CacheWrite5m'),
 'CacheWrite1h',json_extract(e.payload,'$.Usage.CacheWrite1h'),
 'Known',json_extract(e.payload,'$.Usage.Known'),
 'CacheWriteTotal',json_extract(e.payload,'$.Usage.CacheWriteTotal')),
 'prev_input',json_extract(e.payload,'$.Cache.PrevInput'),
 'prev_input_known',json(e.payload -> '$.Cache.PrevInputKnown'))
 FROM samples e JOIN attributed_runs r ON r.id=e.run_id JOIN runs owner ON owner.id=r.owner_id
 ORDER BY e.at,e.seq,e.position`
}

func visitUsageSamples(ctx context.Context, rows *sql.Rows, visit func(UsageSample) error) error {
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var sample UsageSample
		var at, data string
		if err := rows.Scan(&sample.Seq, &sample.Position, &sample.RunID, &sample.ParentRun, &at, &sample.Goal, &sample.Task, &sample.Stage, &sample.Attempt, &sample.Round, &sample.EventKind, &sample.RequestKind, &data); err != nil {
			return fmt.Errorf("read usage sample: %w", err)
		}
		// The SQL projection has no Items, prompt, error body, quota or Cache.Add.
		if err := json.Unmarshal([]byte(data), &sample); err != nil {
			return fmt.Errorf("decode usage sample %d/%d: %w", sample.Seq, sample.Position, err)
		}
		var err error
		if sample.At, err = time.Parse(time.RFC3339, at); err != nil {
			return fmt.Errorf("usage sample time: %w", err)
		}
		if err := visit(sample); err != nil {
			return err
		}
	}
	return rows.Err()
}
