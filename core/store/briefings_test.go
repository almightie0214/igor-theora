package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreBriefingsLifecycle(t *testing.T) {
	t.Run("answer and delivery", briefAnswerCycle)
	t.Run("expiry failure and admission", briefAdmission)
	t.Run("reserved goal", briefReservedGoal)
}

func briefAnswerCycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	if added, err := s.AddBriefing(ctx, 1, 1, "question", at); !added || err != nil {
		t.Fatal(added, err)
	}
	if added, err := s.AddBriefing(ctx, 1, 1, "duplicate", at); added || err != nil {
		t.Fatal(added, err)
	}
	b := mustPendingBrief(t, s, at)
	if b.Text != "question" {
		t.Fatal(b)
	}
	run, err := s.StartRun(ctx, Run{GoalID: BriefGoal, TaskID: BriefTask, Stage: "brief", Round: 1, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerBriefing(ctx, b.ID, run, "answer", at); err != nil {
		t.Fatal(err)
	}
	rows, err := s.UnsentBriefings(ctx, 1, at)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if rows[0].RunID != run || rows[0].AnsweredAt != at {
		t.Fatal(rows)
	}
	checkBriefSent(t, s, b.ID, at)
}

func checkBriefSent(t *testing.T, s *Store, id int64, at time.Time) {
	ctx := context.Background()
	if err := s.MarkBriefingSent(ctx, id, at, false); err != nil {
		t.Fatal(err)
	}
	rows, err := s.UnsentBriefings(ctx, 1, at)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	history, err := s.RecentBriefings(ctx, 1, at)
	if err != nil || len(history) != 1 {
		t.Fatal(history, err)
	}
	if history[0].SentAt != at {
		t.Fatal(history)
	}
}

func mustPendingBrief(t *testing.T, s *Store, at time.Time) Briefing {
	b, err := s.PendingBriefing(context.Background(), at)
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	return *b
}

func briefAdmission(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	if _, err := s.AddBriefing(ctx, 1, 2, "old", at.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddBriefing(ctx, 1, 3, "failed", at); err != nil {
		t.Fatal(err)
	}
	b := mustPendingBrief(t, s, at)
	if b.MessageID != 3 {
		t.Fatal(b)
	}
	if err := s.FailBriefing(ctx, b.ID, "budget_exhausted"); err != nil {
		t.Fatal(err)
	}
	if b, err := s.PendingBriefing(ctx, at); err != nil || b != nil {
		t.Fatal(b, err)
	}
	checkBriefCap(t, s, at)
}

func checkBriefCap(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	for id := int64(4); id < 7; id++ {
		if ok, err := s.AddBriefing(ctx, 1, id, "pending", at); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if _, err := s.AddBriefing(ctx, 1, 7, "full", at); !errors.Is(err, ErrBriefingFull) {
		t.Fatal(err)
	}
	if ok, err := s.AddBriefing(ctx, 1, 4, "duplicate at cap", at); ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := s.AddBriefing(ctx, 1, 8, " ", at); err == nil {
		t.Fatal("empty accepted")
	}
}

func TestBriefGoalQueryBoundaries(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if finished, err := s.AllGoalsFinished(ctx); err != nil || finished {
		t.Fatal(finished, err)
	}
	if times, err := s.TaskTimes(ctx); err != nil || len(times) != 0 {
		t.Fatal(times, err)
	}
	for _, prefix := range []string{"", "theora-", BriefGoal} {
		if ids, err := s.GoalIDsWithPrefix(ctx, prefix); err != nil || len(ids) != 0 {
			t.Fatal(prefix, ids, err)
		}
	}
	rows, err := s.Usage(ctx, "")
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if rows[0] != (UsageRow{ID: BriefGoal}) {
		t.Fatal(rows)
	}
}

func briefReservedGoal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		goals, err := s.Goals(ctx)
		if err != nil || len(goals) != 0 {
			t.Fatal(goals, err)
		}
		task, err := s.Task(ctx, graph.TaskRef{GoalID: BriefGoal, ID: BriefTask})
		if err != nil || task.Status != graph.Blocked || task.BlockedReason != "closed: reserved for brief runs" {
			t.Fatal(task, err)
		}
		if err := s.AddGoal(ctx, graph.Goal{ID: BriefGoal}, nil, nil); err == nil {
			t.Fatal("reserved Goal accepted")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
