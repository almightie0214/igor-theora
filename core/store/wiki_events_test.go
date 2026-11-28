package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkWikiRunReservation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	assertWikiSeedTask(t, s)
	for _, run := range []Run{{}, {StartedAt: time.Now(), Result: "result"}, {StartedAt: time.Now(), Status: "failed"}} {
		if _, err := s.StartWikiRun(ctx, run); err == nil {
			t.Fatalf("invalid wiki run accepted: %+v", run)
		}
	}
	addSeqGoal(t, s, seqGoal("g", "a"))
	checkWikiRunRecords(t, s)
	assertWikiSeedTask(t, s)
	goals, err := s.Goals(ctx)
	if err != nil || len(goals) != 1 || goals[0].ID != "G-1" {
		t.Fatalf("reserved goal visible: %+v %v", goals, err)
	}
	addSeqGoal(t, s, seqGoal("h", "b"))
	goal, err := s.GoalBySeq(ctx, 2)
	if err != nil || goal.ID != "G-2" {
		t.Fatalf("wiki runs consumed extra numbers: %+v %v", goal, err)
	}
}

func assertWikiSeedTask(t *testing.T, s *Store) {
	t.Helper()
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: WikiGoal, ID: WikiTask})
	if err != nil || task.Seq != -5 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "closed:") {
		t.Fatalf("wiki reservation: %+v %v", task, err)
	}
}

func checkWikiRunRecords(t *testing.T, s *Store) {
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: WikiGoal, ID: WikiTask}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	var previous int64
	for range 2 {
		id, err := s.StartWikiRun(ctx, Run{StartedAt: at, Worktree: "wiki-tree", BaseCommit: "main-head"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.LastRun(ctx, ref, "wiki")
		want := Run{ID: id, GoalID: WikiGoal, TaskID: WikiTask, Stage: "wiki", Status: "running", StartedAt: at, Worktree: "wiki-tree", BaseCommit: "main-head"}
		if err != nil || id <= previous || !reflect.DeepEqual(got, want) {
			t.Fatalf("wiki run: %+v %v; want %+v", got, err, want)
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", "{}", at); err != nil {
			t.Fatal(err)
		}
		recordUsage(t, s, id, Usage{Input: 10, Output: 4}, at)
		previous = id
	}
	usage, err := s.Usage(ctx, WikiGoal)
	if err != nil || len(usage) != 1 || usage[0].Input != 20 || usage[0].Output != 8 {
		t.Fatalf("wiki usage: %+v %v", usage, err)
	}
}

func checkWikiQueue(t *testing.T) {
	for _, tc := range []struct {
		name, setup string
		requested   bool
		count, want int
	}{
		{"unfinished", "UPDATE tasks SET status='ready' WHERE goal_id='G-1'", true, 0, 0},
		{"closed", "UPDATE tasks SET status='blocked',blocked_reason='closed' WHERE goal_id='G-1'", true, 0, 0},
		{"mixed", "UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id='T-1'", true, 0, 0},
		{"no_tasks", "DELETE FROM task_edges WHERE goal_id='G-1'; DELETE FROM tasks WHERE goal_id='G-1'", true, 0, 0},
		{"no_request", "UPDATE tasks SET status='done' WHERE goal_id='G-1'", false, 0, 0},
		{"done", "UPDATE tasks SET status='done' WHERE goal_id='G-1'", true, 0, 1},
		{"one_failure", "UPDATE tasks SET status='done' WHERE goal_id='G-1'", true, 1, 1},
		{"two_failures", "UPDATE tasks SET status='done' WHERE goal_id='G-1'", true, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			if tc.requested {
				if err := s.RequestWiki(ctx, ref.GoalID); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.db.Exec(tc.setup); err != nil {
				t.Fatal(err)
			}
			for range tc.count {
				if err := s.FailWiki(ctx, []string{ref.GoalID, ref.GoalID, "missing"}); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.PendingWiki(ctx)
			if err != nil || len(got) != tc.want {
				t.Fatalf("pending wiki: %+v %v; want %d", got, err, tc.want)
			}
			var failed int
			if err := s.db.QueryRow("SELECT wiki_failures FROM goals WHERE id='G-1'").Scan(&failed); err != nil || failed != tc.count {
				t.Fatalf("wiki failure count: %d %v; want %d", failed, err, tc.count)
			}
		})
	}
}

func checkWikiRequests(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	for _, goal := range []string{"G-1", "G-2"} {
		addSeqGoal(t, s, seqGoal(goal, "task"))
		if err := s.RequestWiki(ctx, goal); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RequestWiki(ctx, "G-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id IN ('G-1','G-2')"); err != nil {
		t.Fatal(err)
	}
	assertWikiPending(t, s, []string{"G-1", "G-2"})
	for range 2 {
		if err := s.FailWiki(ctx, []string{"G-1"}); err != nil {
			t.Fatal(err)
		}
	}
	assertWikiPending(t, s, []string{"G-2"})
	if err := s.ConsumeWiki(ctx, []string{"G-1", "G-1"}); err != nil {
		t.Fatal(err)
	}
	var request, failures int
	if err := s.db.QueryRow("SELECT wiki_request,wiki_failures FROM goals WHERE id='G-1'").Scan(&request, &failures); err != nil || request != 0 || failures != 0 {
		t.Fatalf("consumed wiki state: %d %d %v", request, failures, err)
	}
	if err := s.RequestWiki(ctx, "G-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	assertWikiPending(t, r, []string{"G-2", "G-1"})
}

func assertWikiPending(t *testing.T, s *Store, want []string) {
	t.Helper()
	got, err := s.PendingWiki(context.Background())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wiki requests: %+v %v; want %+v", got, err, want)
	}
}

func checkWikiStateErrors(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, write := range []func(context.Context) error{
		func(ctx context.Context) error { return s.RequestWiki(ctx, ref.GoalID) },
		func(ctx context.Context) error { return s.ConsumeWiki(ctx, []string{ref.GoalID}) },
		func(ctx context.Context) error { return s.FailWiki(ctx, []string{ref.GoalID}) },
	} {
		if err := write(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled wiki write: %v", err)
		}
	}
	if _, err := s.PendingWiki(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wiki query: %v", err)
	}
	for _, write := range []func(context.Context, []string) error{s.ConsumeWiki, s.FailWiki} {
		if err := write(context.Background(), nil); err != nil {
			t.Fatalf("empty wiki update: %v", err)
		}
	}
}
