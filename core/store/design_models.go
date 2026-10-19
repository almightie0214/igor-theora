package store

import (
	"context"
	"database/sql"
	"time"
)

// The schema change and its one-time backfill share writer authority.
func addDesignChatModel(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE 0`); err != nil {
		return err
	}
	var found int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('design_chats') WHERE name='model'`).Scan(&found); err != nil {
		return err
	}
	if found != 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE design_chats ADD COLUMN model TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_chats AS c SET model=COALESCE((SELECT CASE WHEN json_valid(t.model) THEN json_remove(t.model,'$.fallback') ELSE t.model END FROM design_turns t WHERE t.chat_id=c.id AND t.model<>'' ORDER BY t.id DESC LIMIT 1),'')`)
	return err
}

// Omitted selections use the room under the same lock as input acceptance.
func designInputSnapshot(ctx context.Context, tx *sql.Tx, chat DesignChat, input DesignTurnInput) (string, error) {
	if input.RequestedModel == nil && chat.Model != "" {
		return chat.Model, nil
	}
	if input.Model == "" {
		return chat.Model, nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_chats SET model=? WHERE id=?`, input.Model, chat.ID)
	return input.Model, err
}

func (s *Store) SetDesignChatModel(ctx context.Context, chat int64, model string, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET model=?,updated_at=? WHERE id=?`, model, timestamp(at), chat); err != nil {
		return err
	}
	return tx.Commit()
}
