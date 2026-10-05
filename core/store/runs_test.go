package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRunHistory(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	var ids []int64
	for _, stage := range []string{"prepare", "implement", "merge", "gate", "implement"} {
		id, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 1, Stage: stage, StartedAt: at, Worktree: "worktree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := s.FinishRun(ctx, ids[3], "succeeded", "", `{"exit":0}`, Usage{Input: 12, Output: 7}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenRuns(ctx, ref)
	if err != nil || len(open) != 4 || open[2].ID != ids[2] {
		t.Fatalf("nested merge/gate runs: %+v %v", open, err)
	}
	last, err := s.LastRun(ctx, ref, "implement")
	if err != nil || last.ID != ids[4] {
		t.Fatalf("latest at same timestamp: %+v %v", last, err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != 5 {
		t.Fatalf("runs: %+v %v", runs, err)
	}
	for i, run := range runs {
		if run.ID != ids[i] {
			t.Fatal("runs not in id order")
		}
	}
	attempt := 2
	filtered, err := s.Runs(ctx, ref, &attempt)
	if err != nil || len(filtered) != 0 {
		t.Fatalf("attempt filter: %+v %v", filtered, err)
	}
}

func TestRunFinishRoundTrip(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	for _, ending := range []struct {
		status  string
		failure graph.Failure
	}{
		{"succeeded", ""}, {"interrupted", graph.Interrupted}, {"failed", graph.ProviderUnavailable},
	} {
		want := Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 1, Stage: "gate", StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"}
		id, err := s.StartRun(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		want.ID, want.Status, want.Failure = id, ending.status, ending.failure
		want.FinishedAt, want.Result, want.Usage = at.Add(time.Minute), `{"exit":0}`, Usage{Input: 12, Output: 7}
		if err := s.FinishRun(ctx, id, want.Status, want.Failure, want.Result, want.Usage, want.FinishedAt); err != nil {
			t.Fatal(err)
		}
		got, err := s.LastRun(ctx, ref, "gate")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v, %v; want %+v", got, err, want)
		}
		if err := s.FinishRun(ctx, id, "failed", graph.GateFailed, "changed", Usage{}, at); !errors.Is(err, ErrRunAlreadyFinished) {
			t.Fatalf("closed run rewritten: %v", err)
		}
		got, err = s.LastRun(ctx, ref, "gate")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("repeated finish changed evidence: %+v, %v; want %+v", got, err, want)
		}
	}
	if err := s.FinishRun(ctx, 999, "succeeded", "", "{}", Usage{}, at); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("missing run finish: %v", err)
	}
}

func TestRunAndEventRejections(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	if _, err := s.LastRun(ctx, ref, "implement"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("missing run: %v", err)
	}
	run := Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "prepare", StartedAt: time.Now()}
	id, err := s.StartRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Run){
		func(r *Run) { r.TaskID = "missing" }, func(r *Run) { r.Stage = "unknown" },
		func(r *Run) { r.ID = id }, func(r *Run) { r.Status = "succeeded" }, func(r *Run) { r.Attempt = 0 },
	} {
		bad := run
		change(&bad)
		if _, err := s.StartRun(ctx, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	before, err := s.LastRun(ctx, ref, "prepare")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		status  string
		failure graph.Failure
		usage   Usage
	}{
		{"running", "", Usage{}}, {"failed", "unknown", Usage{}}, {"succeeded", graph.GateFailed, Usage{}},
		{"interrupted", "", Usage{}}, {"succeeded", "", Usage{Input: -1}},
	} {
		if err := s.FinishRun(ctx, id, test.status, test.failure, "{}", test.usage, time.Now()); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	after, err := s.LastRun(ctx, ref, "prepare")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("invalid finish changed run: %+v %v", after, err)
	}
	if err := s.AppendEvent(ctx, id, "unknown", "{}", time.Now()); err == nil {
		t.Fatal("unknown event kind accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.AppendEvent(cancelled, id, "note", "{}", time.Now()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled append: %v", err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 0 {
		t.Fatalf("rejected events stored: %+v %v", events, err)
	}
}
