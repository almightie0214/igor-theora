package store

import (
	"context"
	"encoding/json"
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

func (s *Store) seedDesignDraft(ctx context.Context, chat int64, id string, body []byte, at time.Time) (revision int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	revision, err = putDesignDraft(ctx, tx, chat, id, body, at)
	if err != nil {
		return 0, err
	}
	return revision, tx.Commit()
}

func (s *Store) seedTaskQuestion(ctx context.Context, ref graph.TaskRef, question int64, model, mode, body string, at time.Time) (chat, turn int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	chat, turn, err = putTaskQuestion(ctx, tx, ref, question, model, mode, body, at)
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

// Model-cycle notes retain their complete payload in ScreenEvents.
func (s *Store) cycleEvents(ctx context.Context) ([]Event, error) {
	events, err := s.ScreenEvents(ctx, 0)
	var out []Event
	for _, event := range events {
		var note map[string]json.RawMessage
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && len(note["model_cycle"]) > 0 && note["model_cycle"][0] == '{' {
			out = append(out, event)
		}
	}
	return out, err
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
func (s *Store) openAssistantAsks(ctx context.Context) ([]AssistantAsk, error) {
	events, err := s.ScreenEvents(ctx, 0)
	if err != nil {
		return nil, err
	}
	var asks []AssistantAsk
	for _, event := range events {
		var note struct {
			Ask *AssistantAsk `json:"assistant_ask"`
		}
		if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil || note.Ask == nil {
			continue
		}
		state, err := assistantAskState(ctx, s.db, event.RunID, note.Ask.Seq)
		if err != nil {
			return nil, err
		}
		if state == "open" {
			ask, err := readAssistantAsk(ctx, s.db, event.RunID, note.Ask.Seq)
			if err != nil {
				return nil, err
			}
			asks = append(asks, ask)
		}
	}
	return asks, nil
}
