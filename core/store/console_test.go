package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestConsoleReadQueries(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	start := func(stage string) int64 {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: stage, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := start("implement")
	if err := s.FinishRun(ctx, old, "succeeded", "", `{}`, Usage{Input: 100, CachedInput: 60, Output: 8}, at); err != nil {
		t.Fatal(err)
	}
	active := start("review")
	start("maestro")
	start("release")
	runs, err := s.LatestTaskRuns(ctx)
	if err != nil || len(runs) != 1 || runs[0].ID != active {
		t.Fatalf("active: %+v %v", runs, err)
	}
	rows, err := s.StageUsage(ctx)
	if err != nil || len(rows) != 4 {
		t.Fatalf("usage: %+v %v", rows, err)
	}
	want := UsageRow{ID: "implement", Runs: 1, Input: 100, Cached: 60, Output: 8}
	for _, row := range rows {
		if row.ID == "implement" && row != want {
			t.Fatal(row)
		}
	}
	times, err := s.TaskTimes(ctx)
	if err != nil || len(times) != 3 || times["g/a"] == "" {
		t.Fatalf("times: %+v %v", times, err)
	}
}

func TestConsoleReadQueriesCanceled(t *testing.T) {
	s := newStore(t)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.TaskTimes(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.LatestTaskRuns(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.StageUsage(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMaestroNoticeSourceIDs(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	old := actionRun(t, s, ref, "implement", "")
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"choose"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil || len(notices) != 1 {
		t.Fatalf("notices: %+v %v", notices, err)
	}
	n := notices[0]
	if n.RunID != id || !n.Limit || n.LimitSeq != events[len(events)-1].Seq || n.At != events[len(events)-1].At.Format(time.RFC3339) {
		t.Fatal(n)
	}
}
