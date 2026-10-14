package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestFailureTransitions(t *testing.T) {
	for _, test := range []struct {
		failure graph.Failure
		status  graph.Status
		reason  string
	}{
		{graph.GateFailed, graph.Blocked, "gate_failed"},
		{graph.ProviderUnavailable, graph.ReadyStatus, ""},
		{graph.ProviderRejected, graph.ReadyStatus, ""},
		{graph.Interrupted, graph.ReadyStatus, ""},
	} {
		t.Run(string(test.failure), func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			before := moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			event := graph.Event{Kind: graph.AttemptFailed, Failure: test.failure, MaxAttempts: 1}
			tr, err := graph.Next(before, event)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			bad := tr
			bad.Attempt++
			if err := s.ApplyTransition(ctx, ref, bad, time.Now()); err == nil {
				t.Fatal("forged attempt accepted")
			}
			bad = tr
			bad.Reason = "forged"
			if err := s.ApplyTransition(ctx, ref, bad, time.Now()); err == nil {
				t.Fatal("forged reason accepted")
			}
			unchanged, err := s.Task(ctx, ref)
			if err != nil || !reflect.DeepEqual(unchanged, before) {
				t.Fatalf("rejection changed row: %+v %v", unchanged, err)
			}
			got := moveTask(t, s, ref, event)
			want := before
			want.Status, want.Attempt, want.BlockedReason, want.MergedCommit = test.status, 1, test.reason, ""
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("task = %+v; want %+v", got, want)
			}
		})
	}
}

func TestEdgeFailureRollsBackGoal(t *testing.T) {
	for _, edges := range [][]graph.Edge{
		{{GoalID: "g", From: "a", To: "missing"}},
		{{GoalID: "g", From: "a", To: "b"}, {GoalID: "g", From: "a", To: "b"}},
	} {
		s := newStore(t)
		err := s.AddGoal(context.Background(), graph.Goal{ID: "g"}, []graph.Task{
			{GoalID: "g", ID: "a", Status: graph.ReadyStatus},
			{GoalID: "g", ID: "b", Status: graph.Pending},
		}, edges)
		if err == nil {
			t.Fatal("invalid edge accepted")
		}
		// The reserved briefing, watch, design and retro Goals and Tasks predate the rejected insert.
		for table, want := range map[string]int{"goals": 4, "tasks": 4, "task_edges": 0} {
			var count int
			if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != want {
				t.Fatalf("partial %s: %d; want %d", table, count, want)
			}
		}
	}
}

func TestRunIdentityFilters(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "other"}, []graph.Task{{GoalID: "other", ID: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	var ids []int64
	for _, run := range []Run{
		{GoalID: "g", TaskID: "a", Attempt: 1}, {GoalID: "g", TaskID: "a", Attempt: 2},
		{GoalID: "g", TaskID: "b", Attempt: 2}, {GoalID: "other", TaskID: "a", Attempt: 2},
	} {
		run.Stage, run.StartedAt = "prepare", at
		id, err := s.StartRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	attempt := 2
	filtered, err := s.Runs(ctx, ref, &attempt)
	if err != nil || len(filtered) != 1 {
		t.Fatalf("filtered runs: %+v %v", filtered, err)
	}
	if filtered[0].ID != ids[1] {
		t.Fatalf("wrong attempt/task: %+v", filtered)
	}
	last, err := s.LastRun(ctx, ref, "prepare")
	if err != nil || last.ID != ids[1] {
		t.Fatalf("last run: %+v %v", last, err)
	}
	if err := s.FinishRun(ctx, ids[0], "succeeded", "", "{}", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenRuns(ctx, ref)
	if err != nil || !reflect.DeepEqual(open, filtered) {
		t.Fatalf("open runs leaked: %+v %v", open, err)
	}
}

func TestEventsStayWithTheirRun(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	var ids []int64
	for range 2 {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "prepare", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		// Notes must pass the usage trigger's JSON parsing; this fixture tests
		// event/run isolation, not malformed payloads.
		if err := s.AppendEvent(ctx, id, "note", `{"text":"payload"}`, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		events, err := s.Events(ctx, id)
		if err != nil || len(events) != 1 {
			t.Fatalf("events: %+v %v", events, err)
		}
		if events[0].RunID != id {
			t.Fatalf("event leaked: %+v", events)
		}
	}
}
