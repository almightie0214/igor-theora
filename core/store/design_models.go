package store

import (
	"context"
	"database/sql"
	"time"
)

// Omitted selections use the room under the same lock as input acceptance.
func designInputSnapshot(ctx context.Context, tx *sql.Tx, chat DesignChat, input DesignTurnInput) (string, error) {
	if input.RequestedModel == nil && chat.Model != "" {
		return chat.Model, nil
	}
	if input.ModelError != nil {
		return "", input.ModelError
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
