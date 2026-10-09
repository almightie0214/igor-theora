package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskEvent(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 9, 2, 3, 4, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "tool_result", `{"output":"full"}`, at); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	event, err := s.TaskEvent(ctx, ref, events[0].Seq)
	if err != nil || event != events[0] {
		t.Fatal(event, err)
	}
	for _, other := range []graph.TaskRef{{GoalID: "g", ID: "b"}, {GoalID: "other", ID: ref.ID}} {
		if _, err := s.TaskEvent(ctx, other, event.Seq); !errors.Is(err, ErrEventNotFound) {
			t.Fatal(other, err)
		}
	}
	if _, err := s.TaskEvent(ctx, ref, event.Seq+1); !errors.Is(err, ErrEventNotFound) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TaskEvent(ctx, ref, event.Seq); err == nil || errors.Is(err, ErrEventNotFound) {
		t.Fatal("database failure must not appear as not found", err)
	}
}
