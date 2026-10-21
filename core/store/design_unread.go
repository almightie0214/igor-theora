package store

import "context"

// MarkDesignTurnsRead clears the unread mark of the listed turns in one
// transaction and reports how many marks it cleared. Inputs that name another
// chat or an already read turn change nothing. The chat row keeps its
// updated_at so the list order does not change when a chat is opened.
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
