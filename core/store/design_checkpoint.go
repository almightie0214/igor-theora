package store

import (
	"context"
	"time"
)

// RequestDesignCompact queues a checkpoint-only turn in the chat's execution slot.
func (s *Store) RequestDesignCompact(ctx context.Context, chat int64, at time.Time) (id int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	id, err = insertDesignTurn(ctx, tx, chat, DesignTurnInput{Text: "압축", Mode: "queue"}, "", at)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET kind='compact' WHERE id=?`, id); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET queue_paused=0 WHERE id=?`, chat); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// CompactDesignChat publishes a checkpoint and marks exactly the completed turns
// it summarized. Never use a maximum turn id: queued inputs can finish out of order.
func (s *Store) CompactDesignChat(ctx context.Context, chat int64, checkpoint string, turns []int64, tainted bool, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return err
	}
	for _, id := range turns {
		res, err := tx.ExecContext(ctx, `UPDATE design_turns SET compacted_at=? WHERE id=? AND chat_id=? AND compacted_at IS NULL AND (COALESCE(answer,'')<>'' OR notice<>'' OR error<>'')`, timestamp(at), id, chat)
		if err = affected(res, err, "compact completed chat turn"); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET checkpoint=?,checkpoint_tainted=(checkpoint_tainted OR ?),updated_at=? WHERE id=?`, checkpoint, tainted, timestamp(at), chat); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetDesignChat forgets context, not history or drafts. Marking the completed
// turns also prevents a summary started before the reset from publishing them.
func (s *Store) ResetDesignChat(ctx context.Context, chat int64, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, chat); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET compacted_at=? WHERE chat_id=? AND compacted_at IS NULL AND (COALESCE(answer,'')<>'' OR notice<>'' OR error<>'')`, timestamp(at), chat); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET checkpoint='',checkpoint_tainted=0,updated_at=? WHERE id=?`, timestamp(at), chat); err != nil {
		return err
	}
	return tx.Commit()
}
