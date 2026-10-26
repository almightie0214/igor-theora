package store

import (
	"context"
	"database/sql"
	"time"
)

func finishDesignChoice(ctx context.Context, tx *sql.Tx, chat DesignChat, _, _ int64, _ string, _ []DesignAnswer, at time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=?,queue_paused=0 WHERE id=?`, timestamp(at), chat.ID)
	return err
}
