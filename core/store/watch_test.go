package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRunsRebuildAddsWatchStage(t *testing.T) {
	for _, cached := range []string{"native", "appended", "absent"} {
		t.Run(cached, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			s := runsStoreWithDefinition(t, path, cached, strings.Replace(schema, ",'watch'", "", 1))
			ref := addTasks(t, s)
			before, events := seedOldRuns(t, s, ref, cached)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			assertRunsRebuilt(t, s, ref, before, events)
			id, err := s.StartRun(context.Background(), Run{GoalID: WatchGoal, TaskID: WatchTask, Stage: "watch", Round: 1, StartedAt: time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)})
			if err != nil || id <= 200 {
				t.Fatal(id, err)
			}
		})
	}
}

func TestUsageShowsWatchStage(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	rows, err := s.Usage(ctx, "")
	if err != nil || len(rows) != 0 {
		t.Fatal("idle reserved Goal visible", rows, err)
	}
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: WatchGoal, TaskID: WatchTask, Stage: "watch", Round: 1, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"ok"}`, Usage{Input: 50, Output: 10}, at); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Usage(ctx, "")
	if err != nil || len(rows) != 1 || rows[0].ID != WatchGoal || rows[0].Input != 50 {
		t.Fatal(rows, err)
	}
	rows, err = s.StageUsage(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != "watch" || rows[0].Output != 10 {
		t.Fatal(rows, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || len(goals) != 0 {
		t.Fatal(goals, err)
	}
}

func TestWatchGoalQueryBoundaries(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, prefix := range []string{"", "theora-", WatchGoal} {
		ids, err := s.GoalIDsWithPrefix(ctx, prefix)
		if err != nil || len(ids) != 0 {
			t.Fatal(ids, err)
		}
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: WatchGoal, ID: WatchTask})
	if err != nil || task.Status != graph.Blocked || task.BlockedReason != "closed: reserved for watch runs" {
		t.Fatal(task, err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: WatchGoal}, nil, nil); err == nil {
		t.Fatal("reserved Goal accepted")
	}
}
