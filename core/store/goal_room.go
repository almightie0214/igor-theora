package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrGoalRoomUnfinished = errors.New("goal room belongs to a goal with unfinished tasks")

const taskUnfinishedSQL = `task.status<>'done' AND NOT (task.status='blocked' AND substr(COALESCE(task.blocked_reason,''),1,8)='closed: ')`
const goalRoomUnfinishedSQL = `EXISTS(SELECT 1 FROM tasks task WHERE task.goal_id=c.goal_id AND ` + taskUnfinishedSQL + `)`
const goalRoomTitleSQL = `'G-'||g.seq||' · '||g.title`

// The caller holds the writer transaction through publication of the first turn.
func findOrCreateGoalRoom(ctx context.Context, tx *sql.Tx, goal, model, mode string, at time.Time) (int64, error) {
	return findOrCreateGoalRoomWithScope(ctx, tx, goal, model, mode, nil, at)
}

// A prepared scope failure only matters when a room must be created.
func findOrCreateGoalRoomWithScope(ctx context.Context, tx *sql.Tx, goal, model, mode string, scopeErr error, at time.Time) (int64, error) {
	var room sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT c.id FROM goals g LEFT JOIN design_chats c ON c.goal_id=g.id
	 WHERE g.id=? AND g.id NOT IN `+reservedGoals, goal).Scan(&room)
	if err != nil || room.Valid {
		return room.Int64, err
	}
	if scopeErr != nil {
		return 0, scopeErr
	}
	if err := checkDesignChatScope(mode, nil); err != nil {
		return 0, err
	}
	var chat int64
	err = tx.QueryRowContext(ctx, `INSERT INTO design_chats(goal_id,title,model,mode,created_at,updated_at)
	 SELECT g.id,`+goalRoomTitleSQL+`,?,?,?,? FROM goals g WHERE g.id=? RETURNING id`, model, mode, timestamp(at), timestamp(at), goal).Scan(&chat)
	return chat, err
}

func linkGoalRoom(ctx context.Context, tx *sql.Tx, chat int64, goal string) error {
	_, err := tx.ExecContext(ctx, `UPDATE design_chats SET goal_id=?1 WHERE id=?2 AND goal_id IS NULL
	 AND NOT EXISTS(SELECT 1 FROM design_chats WHERE goal_id=?1)`, goal, chat)
	return err
}
