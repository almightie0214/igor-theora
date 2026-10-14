package store

import (
	"context"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunsStageRetroRebuild(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s := runsStoreWithDefinition(t, path, "native", strings.Replace(schema, ",'retro'", "", 1))
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"keep":"event"}`, at); err != nil {
		t.Fatal(err)
	}
	before, err := s.Events(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after, err := s.Events(ctx, id)
	if err != nil || len(after) != 1 || after[0] != before[0] {
		t.Fatalf("events %+v %v", after, err)
	}
	assertRetroReserved(t, s, ctx, id, at)
}

func assertRetroReserved(t *testing.T, s *Store, ctx context.Context, id int64, at time.Time) {
	task, err := s.Task(ctx, graph.TaskRef{GoalID: RetroGoal, ID: RetroTask})
	if err != nil || task.Status != graph.Blocked || task.BlockedReason != "closed: reserved for retro runs" {
		t.Fatalf("reserved %+v %v", task, err)
	}
	retroID, err := s.StartRun(ctx, Run{GoalID: RetroGoal, TaskID: RetroTask, Stage: "retro", StartedAt: at})
	if err != nil || retroID <= id {
		t.Fatalf("retro id %d %v", retroID, err)
	}
	latest, err := s.LatestTaskRuns(ctx)
	if err != nil || len(latest) != 1 || latest[0].ID != id {
		t.Fatalf("latest %+v %v", latest, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range goals {
		if g.ID == RetroGoal {
			t.Fatal("reserved goal listed")
		}
	}
	assertRetroIdempotent(t, s, ctx, retroID, at)
}

func assertRetroIdempotent(t *testing.T, s *Store, ctx context.Context, retroID int64, at time.Time) {
	if err := s.FinishRun(ctx, retroID, "succeeded", "", `{"cards":[]}`, Usage{}, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := addRetroTask(s.db); err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: RetroGoal, ID: RetroTask}, nil)
	if err != nil || len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("idempotent %+v %v", runs, err)
	}
}
