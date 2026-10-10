package briefer

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLogKeepsTaskExecutionAfterCurateAndLand(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	b := Actions{Ctx: context.Background(), Store: s}
	writeTaskLogStage(t, s, "implement", 1, "old attempt", false)
	writeTaskLogStage(t, s, "implement", 2, "implement marker", false)
	writeTaskLogStage(t, s, "curate", 0, "digest marker", false)
	writeTaskLogStage(t, s, "land", 1, "landing marker", false)
	writeTaskLogStage(t, s, "review", 2, "review marker", false)
	writeTaskLogStage(t, s, "merge", 2, "merge marker", false)
	before, err := b.Log("g1/t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"implement marker", "review marker", "merge marker"} {
		if !strings.Contains(before, marker) {
			t.Fatalf("Task log lost %s: %s", marker, before)
		}
	}
	for _, marker := range []string{"old attempt", "digest marker", "landing marker"} {
		if strings.Contains(before, marker) {
			t.Fatalf("Task log includes %s: %s", marker, before)
		}
	}
	for _, row := range []struct {
		stage   string
		attempt int
		failed  bool
	}{
		{"curate", 0, false}, {"curate", 0, true}, {"land", 1, false}, {"land", 1, true},
	} {
		writeTaskLogStage(t, s, row.stage, row.attempt, "auxiliary marker", row.failed)
		got, err := b.Log("g1/t1", 100)
		if err != nil || got != before {
			t.Fatalf("after %s failed=%t: %s %v; want %s", row.stage, row.failed, got, err, before)
		}
	}
}

func writeTaskLogStage(t *testing.T, s *store.Store, stage string, attempt int, marker string, failed bool) {
	ctx := context.Background()
	at := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: attempt, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"message":"`+marker+`"}`, at); err != nil {
		t.Fatal(err)
	}
	status, cause := "succeeded", graph.Failure("")
	if failed {
		status, cause = "failed", graph.InternalError
	}
	if err := s.FinishRun(ctx, id, status, cause, `{}`, store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
}
