package store

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

func (s *Store) RequestDesignCompact(ctx context.Context, chat int64, at time.Time) (id int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	id, err = insertDesignTurn(ctx, tx, chat, DesignTurnInput{Text: lang.Text(lang.Current(), "압축"), Mode: "queue"}, "", at)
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

// Mark exactly the summarized turns; a maximum turn id would include queued inputs that finish out of order.
func (s *Store) CompactDesignChat(ctx context.Context, chat int64, checkpoint string, turns []int64, tainted bool, version int64, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return err
	}
	if c.ContextVersion != version {
		return errors.New("design chat context changed during compaction")
	}
	for _, id := range turns {
		res, err := tx.ExecContext(ctx, `UPDATE design_turns SET compacted_at=? WHERE id=? AND chat_id=? AND compacted_at IS NULL AND (COALESCE(answer,'')<>'' OR notice<>'' OR error<>'')`, timestamp(at), id, chat)
		if err = affected(res, err, "compact completed chat turn"); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET checkpoint=?,checkpoint_tainted=(checkpoint_tainted OR ?),context_version=context_version+1,updated_at=? WHERE id=?`, checkpoint, tainted, timestamp(at), chat); err != nil {
		return err
	}
	return tx.Commit()
}

const taskQuestionResetSQL = `UPDATE design_turns AS t SET compacted_at=NULL WHERE t.chat_id=?3 AND t.kind='task_question'
 AND EXISTS(SELECT 1 FROM human_questions q WHERE q.seq=t.task_question_seq)
 AND EXISTS(SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1)`

// Pending task questions remain context; the version also invalidates summaries that started before reset.
func (s *Store) ResetDesignChat(ctx context.Context, chat int64, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET compacted_at=? WHERE chat_id=? AND compacted_at IS NULL AND (COALESCE(answer,'')<>'' OR notice<>'' OR error<>'')`, timestamp(at), chat); err != nil {
		return err
	}
	if c.TaskGoalID != "" && c.TaskID != "" {
		if _, err = tx.ExecContext(ctx, humanQuestionsSQL(humanTaskSQL)+taskQuestionResetSQL, c.TaskGoalID, c.TaskID, chat); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET checkpoint='',checkpoint_tainted=0,context_version=context_version+1,updated_at=? WHERE id=?`, timestamp(at), chat); err != nil {
		return err
	}
	return tx.Commit()
}
