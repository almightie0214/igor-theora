package store

import (
	"database/sql"
	"time"
)

const WatchGoal = "theora-babysitter"
const WatchTask = "babysitter"

func addWatchTask(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	at := timestamp(time.Now())
	if _, err = tx.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, WatchGoal, "Direction checks", "Reserved for watch runs", at); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES(?,?,?,?,'blocked','closed: reserved for watch runs',?,?) ON CONFLICT(goal_id,id) DO NOTHING`, WatchGoal, WatchTask, "Direction checks", "Reserved for watch runs", at, at); err != nil {
		return err
	}
	return tx.Commit()
}
