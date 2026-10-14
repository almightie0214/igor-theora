package store

import (
	"context"
	"database/sql"
	"time"
)

const RetroGoal = "theora-retro"
const RetroTask = "retro"

func addRetroTask(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	at := timestamp(time.Now())
	if _, err = tx.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, RetroGoal, "Retrospectives", "Reserved for retro runs", at); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES(?,?,?,?,'blocked','closed: reserved for retro runs',?,?) ON CONFLICT(goal_id,id) DO NOTHING`, RetroGoal, RetroTask, "Retrospectives", "Reserved for retro runs", at, at); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RetroReviews(ctx context.Context, since, until time.Time) ([]Run, error) {
	return s.runs(ctx, "stage IN ('review','goal_review') AND started_at>=? AND started_at<?", timestamp(since), timestamp(until))
}
