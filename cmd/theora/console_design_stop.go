package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func (c *consoleControl) designStop(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	s := target.Store
	var input struct {
		Chat int64 `json:"chat"`
		Turn int64 `json:"turn"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Chat <= 0 || input.Turn <= 0 {
		return nil, 400, errors.New(lang.Text(language, "chat과 turn은 양수여야 합니다"))
	}
	err := s.StopDesignTurn(ctx, input.Chat, input.Turn, c.now())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, 404, errors.New(lang.Text(language, "대화 또는 턴을 찾을 수 없습니다"))
	case errors.Is(err, store.ErrDesignTurnChatMismatch), errors.Is(err, store.ErrDesignTurnNotPending):
		return nil, 409, err
	case err != nil:
		return designWriteError(ctx, s, input.Chat, err)
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": input.Chat, "turn": input.Turn}, 200, nil
}

// A stop acknowledgement is durable intent, not the end of run cleanup.
func designStopping(ctx context.Context, s *store.Store, turns []store.DesignTurn) (map[int64]bool, error) {
	ids := make(map[int64]bool)
	for _, turn := range turns {
		if turn.Error == store.DesignTurnStopped && turn.RunID != 0 {
			ids[turn.RunID] = false
		}
	}
	if len(ids) == 0 {
		return ids, nil
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: store.DesignGoal, ID: store.DesignTask}, nil)
	for _, run := range runs {
		if _, ok := ids[run.ID]; ok {
			ids[run.ID] = run.Status == "running"
		}
	}
	return ids, err
}
