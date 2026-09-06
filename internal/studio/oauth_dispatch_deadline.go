package studio

import (
	"context"
	"encoding/json"
	"math"
	"time"
)

// The persisted budget, not the caller's deadline or the transport safety cap,
// owns the remaining Run allowance. Detached evidence writes use another context.
func (s *Store) oauthExecutionContext(ctx context.Context, run AgentRunID, started time.Time) (context.Context, context.CancelFunc, error) {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
		return nil, nil, err
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, nil, err
	}
	if b.Limits.WallMilliseconds == nil {
		child, cancel := context.WithCancel(ctx)
		return child, cancel, nil
	}
	remaining := uint64(0)
	if b.WallMilliseconds < b.Limits.WallMilliseconds.Value {
		remaining = b.Limits.WallMilliseconds.Value - b.WallMilliseconds
	}
	// A very large explicit allowance must not wrap time.Duration negative.
	maxMillis := uint64(math.MaxInt64 / int64(time.Millisecond))
	if remaining > maxMillis {
		remaining = maxMillis
	}
	child, cancel := context.WithDeadline(ctx, started.Add(time.Duration(remaining)*time.Millisecond))
	return child, cancel, nil
}

func oauthElapsedMilliseconds(started time.Time) uint64 {
	elapsed := time.Since(started)
	// Round up so repeated sub-millisecond calls cannot evade cumulative accounting.
	millis := uint64(elapsed / time.Millisecond)
	if elapsed%time.Millisecond != 0 {
		millis++
	}
	return millis
}
