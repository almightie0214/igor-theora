package briefer

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestActionsTellWakesOnce(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	wakes := 0
	actions := Actions{Ctx: ctx, Store: s, ID: 7, Wake: func() { wakes++ }}
	if _, err := actions.Tell("g1/t1", "instruction"); !errors.Is(err, store.ErrTellNotStarted) || wakes != 0 {
		t.Fatalf("unstarted tell: %v, wakes=%d", err, wakes)
	}
	now := time.Date(2026, 10, 10, 3, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: 1, StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"전달했습니다", "이미 전달됨"} {
		text, err := actions.Tell("g1/t1", "원문 지시")
		if err != nil || text != want || wakes != 1 {
			t.Fatalf("tell %d: %q, %v, wakes=%d", i, text, err, wakes)
		}
	}
	for _, target := range []string{store.BriefGoal + "/" + store.BriefTask, "invalid", "g1/absent"} {
		if _, err := actions.Tell(target, "instruction"); err == nil || wakes != 1 {
			t.Fatalf("rejected tell %q: %v, wakes=%d", target, err, wakes)
		}
	}
	if _, err := actions.Tell("g1/t1", ""); !errors.Is(err, store.ErrTellEmpty) || wakes != 1 {
		t.Fatalf("empty tell: %v, wakes=%d", err, wakes)
	}
	checkTellMessage(t, ctx, s, id)
}

func checkTellMessage(t *testing.T, ctx context.Context, s *store.Store, id int64) {
	events, err := s.OperatorMessages(ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || len(events) != 1 || events[0].RunID != id {
		t.Fatalf("operator messages: %+v, %v", events, err)
	}
	var note struct {
		Message map[string]string `json:"operator_message"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil {
		t.Fatal(err)
	}
	if note.Message["text"] != "원문 지시" || note.Message["key"] != "briefing:7" || note.Message["by"] != "human" || note.Message["via"] != "telegram" {
		t.Fatalf("operator message: %+v", note)
	}
}
