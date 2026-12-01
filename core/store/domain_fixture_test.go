package store

import (
	"context"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Fixtures bind existing rows without claiming a queued turn or publishing an answer.
func (s *Store) seedDesignRun(ctx context.Context, id, run int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = recordDesignExecution(ctx, tx, id, run); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_turns SET run_id=? WHERE id=?`, run, id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) seedDesignDraft(ctx context.Context, chat int64, id string, body []byte, at time.Time) (draftID string, revision int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer rollback(tx, &err)
	draftID, revision, err = putDesignDraft(ctx, tx, chat, id, body, at)
	if err != nil {
		return "", 0, err
	}
	return draftID, revision, tx.Commit()
}

func (s *Store) seedTaskQuestion(ctx context.Context, ref graph.TaskRef, question int64, model, body string, at time.Time) (chat, turn int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	chat, turn, err = putTaskQuestion(ctx, tx, ref, question, model, body, at)
	if err != nil {
		return 0, 0, err
	}
	return chat, turn, tx.Commit()
}

func (s *Store) seedModelTurn(ctx context.Context, ref graph.TaskRef, plan ModelTurn, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = RecordModelTurnTx(ctx, tx, ref, plan, at); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) seedChatMark(ctx context.Context, key string, ref graph.TaskRef, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = insertChatMark(ctx, tx, key, ref, at); err != nil {
		return err
	}
	return tx.Commit()
}

// Decision tests observe the surviving state reader and the canonical ask row.
