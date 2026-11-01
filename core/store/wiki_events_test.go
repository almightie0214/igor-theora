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
	ref := graph.TaskRef{GoalID: WikiGoal, ID: WikiTask}
	if _, err := s.Task(ctx, ref); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("wiki task must be lazy: %v", err)
	}
	for _, run := range []Run{{}, {StartedAt: time.Now(), Result: "result"}, {StartedAt: time.Now(), Status: "failed"}} {
		if _, err := s.StartWikiRun(ctx, run); err == nil {
			t.Fatalf("invalid wiki run accepted: %+v", run)
		}
	}
	addSeqGoal(t, s, seqGoal("g", "a"))
	checkWikiRunRecords(t, s)
	task, err := s.Task(ctx, ref)
	if err != nil || task.Seq != 5 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "closed:") {
		t.Fatalf("wiki reservation: %+v %v", task, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || len(goals) != 1 || goals[0].ID != "g" {
		t.Fatalf("reserved goal visible: %+v %v", goals, err)
	}
	addSeqGoal(t, s, seqGoal("h", "b"))
	goal, err := s.GoalBySeq(ctx, 6)
	if err != nil || goal.ID != "h" {
		t.Fatalf("wiki reservation consumed extra numbers: %+v %v", goal, err)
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
		if err := s.FinishRun(ctx, id, "succeeded", "", "{}", Usage{Input: 10, Output: 4}, at); err != nil {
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
		name, status, runStatus string
		failure                 graph.Failure
		count, want             int
	}{
		{"unfinished", "ready", "", "", 0, 0},
		{"closed", "blocked", "", "", 0, 0},
		{"done", "done", "", "", 0, 1},
		{"one_failure", "done", "failed", graph.InternalError, 1, 1},
		{"two_failures", "done", "failed", graph.ProviderUnavailable, 2, 0},
		{"interrupted_status", "done", "interrupted", graph.Interrupted, 2, 1},
		{"interrupted_failure", "done", "failed", graph.Interrupted, 2, 1},
		{"success_is_not_publication", "done", "succeeded", "", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
			id := actionRun(t, s, ref, "merge", "")
			if err := s.RequestWiki(ctx, id, ref.GoalID, at); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec("UPDATE tasks SET status=?,blocked_reason='closed' WHERE goal_id='g'", tc.status); err != nil {
				t.Fatal(err)
			}
			for range tc.count {
				wiki, err := s.StartWikiRun(ctx, Run{StartedAt: at})
				if err != nil {
					t.Fatal(err)
				}
				// Duplicate notes and members still identify only one failed run.
				for range 2 {
					if err := s.AppendEvent(ctx, wiki, "note", `{"wiki_goals":["g","g","other"]}`, at); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.FinishRun(ctx, wiki, tc.runStatus, tc.failure, "{}", Usage{}, at); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.PendingWiki(ctx)
			if err != nil || len(got) != tc.want {
				t.Fatalf("pending wiki: %+v %v; want %d", got, err, tc.want)
			}
		})
	}
}

func checkWikiNotes(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	for _, goal := range []string{"z", "a"} {
		addSeqGoal(t, s, seqGoal(goal, "task"))
		id := actionRun(t, s, graph.TaskRef{GoalID: goal, ID: "task"}, "merge", "")
		for range 2 {
			if err := s.RequestWiki(ctx, id, goal, at); err != nil {
				t.Fatal(err)
			}
		}
		events, err := s.Events(ctx, id)
		if err != nil || len(events) != 1 || events[0].Payload != `{"wiki_request":"`+goal+`"}` {
			t.Fatalf("wiki request duplicated: %+v %v", events, err)
		}
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id IN ('a','z')"); err != nil {
		t.Fatal(err)
	}
	got, err := s.PendingWiki(ctx)
	if err != nil || !reflect.DeepEqual(got, []string{"z", "a"}) {
		t.Fatalf("wiki request order: %+v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.PendingWiki(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wiki query: %v", err)
	}
}
