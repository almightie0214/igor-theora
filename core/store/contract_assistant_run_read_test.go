package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func checkAssistantRunReads(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	_, first := newDesignChat(t, s, "first chat", at)
	_, second := newDesignChat(t, s, "second chat", at)
	firstRun := askRun(t, s, first, 1, at)
	secondRun := askRun(t, s, second, 1, at)
	for _, run := range []int64{firstRun, secondRun} {
		if active, err := s.AssistantRunActive(ctx, run); err != nil || !active {
			t.Fatalf("run %d active = %t, %v", run, active, err)
		}
	}
}

func askRun(t *testing.T, s *Store, turn, seq int64, at time.Time) int64 {
	ctx := context.Background()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	designError(t, s.seedDesignRun(ctx, turn, run), nil)
	payload := fmt.Sprintf(`{"assistant_ask":{"seq":%d,"at":%q,"kind":"run","reason":"r"}}`, seq, timestamp(at))
	designError(t, s.AppendEvent(ctx, run, "note", payload, at), nil)
	return run
}
