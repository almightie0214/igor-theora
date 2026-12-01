package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var ErrForwardDeleted = errors.New("forwarded chat was deleted")

// The key identifies a forwarded answer, even when its source metadata later changes.
func (s *Store) AddForwardChat(ctx context.Context, key string, input DesignTurnInput, at time.Time, keep bool) (chat int64, turn int64, err error) {
	input.RequestID = key
	return s.addInputChat(ctx, key, input, at, keep)
}

// Creation identity stays fixed across retries.
func (s *Store) AddTopicChat(ctx context.Context, chat, turn int64, input DesignTurnInput, at time.Time) (chatID int64, turnID int64, err error) {
	key := fmt.Sprintf("newchat:%d:%d", chat, turn)
	input.RequestID = key
	input.Mode = "queue"
	return s.addInputChat(ctx, key, input, at, true)
}

func (s *Store) addInputChat(ctx context.Context, key string, input DesignTurnInput, at time.Time, keep bool) (chat int64, turn int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	err = tx.QueryRowContext(ctx, `SELECT chat_id,id FROM design_turns WHERE request_id=?`, key).Scan(&chat, &turn)
	if err == nil {
		return chat, turn, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, err
	}
	if keep {
		inserted, err := insertChatMark(ctx, tx, key, graph.TaskRef{}, at)
		if err != nil {
			return 0, 0, err
		}
		if !inserted {
			return 0, 0, ErrForwardDeleted
		}
	}
	if err = checkDesignTurnInput(input); err != nil {
		return 0, 0, err
	}
	chat, err = createDesignInputChat(ctx, tx, input, at)
	if err != nil {
		return 0, 0, err
	}
	hash, err := designRequestHash(chat, input)
	if err != nil {
		return 0, 0, err
	}
	turn, err = insertDesignTurn(ctx, tx, chat, input, hash, at)
	if err != nil {
		return 0, 0, err
	}
	_, err = insertChatMark(ctx, tx, fmt.Sprintf("delivery:%d:%d", chat, turn), graph.TaskRef{}, at)
	if err != nil {
		return 0, 0, err
	}
	return chat, turn, tx.Commit()
}

func (s *Store) HandoverTurn(ctx context.Context, key string) (DesignTurn, error) {
	turns, err := designTurns(ctx, s.db, `t.request_id=?`, key)
	if err != nil {
		return DesignTurn{}, err
	}
	if len(turns) == 0 {
		return DesignTurn{}, sql.ErrNoRows
	}
	return turns[0], nil
}

func placeholders(count int) string {
	marks := make([]string, count)
	for i := range marks {
		marks[i] = "?"
	}
	return strings.Join(marks, ",")
}
