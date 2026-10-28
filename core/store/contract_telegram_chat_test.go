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
	asks, err := s.PendingAssistantAsks(ctx)
	designError(t, err, nil)
	if len(asks) != 2 || asks[0].RunID != firstRun || asks[1].RunID != secondRun {
		t.Fatalf("asks = %+v", asks)
	}
	for _, run := range []int64{firstRun, secondRun} {
		if active, err := s.AssistantRunActive(ctx, run); err != nil || !active {
			t.Fatalf("run %d active = %t, %v", run, active, err)
		}
	}
	checkAskReadsByRun(t, s, at)
	checkBlockedReadsByRun(t, s, at)
}

func checkAskReadsByRun(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	_, turn := newDesignChat(t, s, "ask after finish", at)
	run := askRun(t, s, turn, 2, at)
	if err := s.FinishRun(ctx, run, "succeeded", "", "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	asks, err := s.PendingAssistantAsks(ctx)
	designError(t, err, nil)
	for _, ask := range asks {
		if ask.RunID == run {
			t.Fatalf("finished run ask = %+v", ask)
		}
	}
	if len(asks) != 2 {
		t.Fatalf("asks = %+v", asks)
	}
}

func checkBlockedReadsByRun(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	for _, note := range []string{"first", "second"} {
		designError(t, s.AppendEvent(ctx, run, "note", fmt.Sprintf(`{"assistant_blocked":{"source":%q}}`, note), at), nil)
	}
	for range 2 {
		_, turn := newDesignChat(t, s, "blocked turns", at)
		designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	}
	events, err := s.AssistantBlockedEvents(ctx)
	designError(t, err, nil)
	if len(events) != 2 || events[0].Payload == events[1].Payload || events[0].Seq >= events[1].Seq || events[0].RunID != run {
		t.Fatalf("blocked events = %+v", events)
	}
}

func askRun(t *testing.T, s *Store, turn, seq int64, at time.Time) int64 {
	ctx := context.Background()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	payload := fmt.Sprintf(`{"assistant_ask":{"seq":%d,"at":%q,"kind":"run","reason":"r"}}`, seq, timestamp(at))
	designError(t, s.AppendEvent(ctx, run, "note", payload, at), nil)
	return run
}
