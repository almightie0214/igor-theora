package main

import (
	"context"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing"
	"time"
)

func telegramAsked(t *testing.T, s *store.Store) (graph.TaskRef, int64) {
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(context.Background(), id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "어느 쪽?\n질문 원문", MaxAttempts: 1})
	return ref, id
}

func telegramEscalate(t *testing.T, s *store.Store) int64 {
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"escalate","reason":"사람 선택"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func telegramGateBlocked(t *testing.T, s *store.Store) (graph.TaskRef, int64) {
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(context.Background(), id, "failed", graph.GateFailed, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	return ref, id
}

func telegramWait[T any](t *testing.T, ctx context.Context, ch <-chan T, what string) T {
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatalf("%s did not arrive before the test deadline", what)
		var none T
		return none
	}
}
