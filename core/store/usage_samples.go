package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// A nil token count means the provider did not report that count.
type SampleUsage struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h *int64
}

// One model or judge call is one row; judge rows belong to the judge totals, not to analysis.
type UsageSample struct {
	At          time.Time
	Goal, Task  string
	Stage       string
	Attempt     int
	Round       int
	RequestKind string
	Provider    *string
	Account     *string
	Model       *string
	Effort      *string
	ServiceTier *string
	Status      *string
	Usage       SampleUsage
	PrevInput   *int64
}

// Nil time bounds are unbounded; a non-nil bound includes the zero instant.
// The callback must not use this Store's single connection while the read transaction is open.
func (s *Store) UsageSamples(ctx context.Context, from, to *time.Time, visit func(UsageSample) error) (err error) {
	if from != nil && to != nil && !from.Before(*to) {
		return fmt.Errorf("usage samples: from must be before to")
	}
	if visit == nil {
		return fmt.Errorf("usage samples: missing visitor")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	where, args := "u.kind<>'judge'", []any{}
	if from != nil {
		where += " AND u.at>=?"
		args = append(args, quotaHistoryBound(*from))
	}
	if to != nil {
		where += " AND u.at<?"
		args = append(args, quotaHistoryBound(*to))
	}
	rows, err := tx.QueryContext(ctx, usageSamplesSQL(where), args...)
	if err != nil {
		return fmt.Errorf("query usage samples: %w", err)
	}
	if err = visitUsageSamples(ctx, rows, visit); err != nil {
		return err
	}
	return tx.Commit()
}

// Attempt and round come from the root run owning the row, and stage is the row's own stage.
func usageSamplesSQL(where string) string {
	return `SELECT u.at,u.goal_id,u.task_id,u.stage,u.kind,u.provider,u.account,u.model,u.effort,u.tier,u.status,
 u.input,u.cached_input,u.output,u.cache_write_5m,u.cache_write_1h,u.prev_input,o.attempt,o.round
 FROM usage u JOIN runs o ON o.id=u.owner_run
 WHERE ` + where + `
 ORDER BY u.at,u.id`
}

func visitUsageSamples(ctx context.Context, rows *sql.Rows, visit func(UsageSample) error) error {
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var sample UsageSample
		var at string
		if err := rows.Scan(&at, &sample.Goal, &sample.Task, &sample.Stage, &sample.RequestKind,
			&sample.Provider, &sample.Account, &sample.Model, &sample.Effort, &sample.ServiceTier, &sample.Status,
			&sample.Usage.Input, &sample.Usage.CachedInput, &sample.Usage.Output,
			&sample.Usage.CacheWrite5m, &sample.Usage.CacheWrite1h, &sample.PrevInput, &sample.Attempt, &sample.Round); err != nil {
			return fmt.Errorf("read usage sample: %w", err)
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
