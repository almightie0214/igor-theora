package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// seedWatchTask models rows written by an older binary, not Open initialization.
func seedWatchTask(t *testing.T, s *Store) {
	at := "2026-10-08T00:00:00Z"
	if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,created_at,seq) VALUES('theora-babysitter','Direction checks','Reserved for watch runs',?,(SELECT coalesce(max(seq),0)+1 FROM goals))`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at,seq) VALUES('theora-babysitter','babysitter','Direction checks','Reserved for watch runs','blocked','closed: reserved for watch runs',?,?,(SELECT coalesce(max(seq),0)+1 FROM tasks))`, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestOpenKeepsOldWatchRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	seedWatchTask(t, s)
	id, err := s.StartRun(context.Background(), Run{GoalID: "theora-babysitter", TaskID: "babysitter", Stage: "watch", Round: 1, StartedAt: time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)})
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
	for _, table := range []string{"goals", "tasks"} {
		var count int
		if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 4 {
			t.Fatal(table, count, err)
		}
	}
	row, err := s.LastRun(context.Background(), graph.TaskRef{GoalID: "theora-babysitter", ID: "babysitter"}, "watch")
	if err != nil || row.ID != id || row.Stage != "watch" || row.Status != "running" {
		t.Fatal(row, err)
	}
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "theora-babysitter", ID: "babysitter"})
	if err != nil || task.Status != graph.Blocked || task.BlockedReason != "closed: reserved for watch runs" {
		t.Fatal(task, err)
	}
}

func TestUsageShowsWatchStage(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	rows, err := s.Usage(ctx, "")
	if err != nil || len(rows) != 0 {
		t.Fatal("idle reserved Goal visible", rows, err)
	}
	seedWatchTask(t, s)
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: "theora-babysitter", TaskID: "babysitter", Stage: "watch", Round: 1, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"ok"}`, Usage{Input: 50, Output: 10}, at); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Usage(ctx, "")
	if err != nil || len(rows) != 1 || rows[0].ID != "theora-babysitter" || rows[0].Input != 50 {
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
	seedWatchTask(t, s)
	ctx := context.Background()
	for _, prefix := range []string{"", "theora-", "theora-babysitter"} {
		ids, err := s.GoalIDsWithPrefix(ctx, prefix)
		if err != nil || len(ids) != 0 {
			t.Fatal(ids, err)
		}
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "theora-babysitter", ID: "babysitter"})
	if err != nil || task.Status != graph.Blocked || task.BlockedReason != "closed: reserved for watch runs" {
		t.Fatal(task, err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "theora-babysitter"}, nil, nil); err == nil {
		t.Fatal("reserved Goal accepted")
	}
}
