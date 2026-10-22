package store

import "context"

// Leaves the chat's updated_at unchanged so opening a chat does not reorder the list.
func (s *Store) MarkDesignTurnsRead(ctx context.Context, chat int64, turns []int64) (read int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return 0, err
	}
	if len(turns) == 0 {
		return 0, tx.Commit()
	}
	args := make([]any, 0, len(turns)+1)
	args = append(args, chat)
	for _, turn := range turns {
		args = append(args, turn)
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET unread=0 WHERE chat_id=? AND unread=1 AND id IN (`+placeholders(len(turns))+`)`, args...)
	if err != nil {
		return 0, err
	}
	if read, err = res.RowsAffected(); err != nil {
		return 0, err
	}
	return read, tx.Commit()
}
