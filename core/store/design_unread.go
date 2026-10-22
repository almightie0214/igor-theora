package store

import "context"

func (s *Store) DesignUnreadByChat(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.chat_id, count(*) FROM design_turns t JOIN design_chats c ON c.id=t.chat_id WHERE t.unread=1 AND c.kind<>'telegram' GROUP BY t.chat_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[int64]int64)
	for rows.Next() {
		var chat, count int64
		if err := rows.Scan(&chat, &count); err != nil {
			return nil, err
		}
		counts[chat] = count
	}
	return counts, rows.Err()
}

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
