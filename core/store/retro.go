package store

import (
	"context"
	"time"
)

const RetroGoal = "-2"
const RetroTask = "-2"

func (s *Store) RetroReviews(ctx context.Context, since, until time.Time) ([]Run, error) {
	return s.runs(ctx, "stage IN ('review','goal_review') AND started_at>=? AND started_at<?", timestamp(since), timestamp(until))
}
