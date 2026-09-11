package studio

import (
	"context"
	"encoding/json"
	"time"
)

// A notification requests fresh owner checks; it never grants execution. Only
// committed account observations and settlement signal this channel.
func (s *Store) AvailabilityChanges() <-chan struct{} {
	s.availabilityMu.Lock()
	defer s.availabilityMu.Unlock()
	if s.availability == nil {
		s.availability = make(chan struct{})
	}
	return s.availability
}
func (s *Store) signalAvailability() {
	s.availabilityMu.Lock()
	defer s.availabilityMu.Unlock()
	if s.availability != nil {
		close(s.availability)
	}
	s.availability = make(chan struct{})
}

// No arbitrary retry interval: wait for an explicit fresh observation, settlement,
// cancellation, or the existing cumulative wall deadline.
func (s *Store) WaitForCapacity(ctx context.Context, run AgentRunID, changed <-chan struct{}) error {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
		return err
	}
	var budget BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		return err
	}
	if limit := budget.Limits.WallMilliseconds; limit != nil && newLoopBudget(budget).elapsed() >= limit.Value {
		return ErrConflict
	}
	bounded, cancel := newLoopBudget(budget).executionContext(ctx)
	defer cancel()
	reset, err := s.nextQuotaReset(ctx)
	if err != nil {
		return err
	}
	if !reset.IsZero() {
		var stop context.CancelFunc
		bounded, stop = context.WithDeadline(bounded, reset)
		defer stop()
	}
	select {
	case <-changed:
		return nil
	case <-bounded.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil // execution boundary records the budget stop after checking effects
	}
}

// Only a reported, future reset following an exhausted observation wakes a wait.
func (s *Store) nextQuotaReset(ctx context.Context) (time.Time, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='quota'`)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	now := time.Now()
	var reset time.Time
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return reset, err
		}
		var q QuotaObservation
		if err := json.Unmarshal(raw, &q); err != nil {
			return reset, err
		}
		for _, w := range q.Windows {
			if w.UsedPercent == nil || *w.UsedPercent < 100 || !w.ResetAt.After(now) || !w.ResetAt.After(q.ObservedAt) {
				continue
			}
			if reset.IsZero() || w.ResetAt.Before(reset) {
				reset = w.ResetAt
			}
		}
	}
	return reset, rows.Err()
}
