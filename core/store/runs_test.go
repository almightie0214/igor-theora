package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRunFinishStoresModel(t *testing.T) {
	first := `{"Provider":"codex","Model":"gpt-6.1-sol"}`
	last := `{"Provider":"codex","Model":"gpt-6-luna"}`
	for _, test := range []struct {
		name, status, want string
		failure            graph.Failure
		responses          []string
	}{
		{"last", "succeeded", "codex/gpt-6-luna", "", []string{first, last}},
		{"none", "succeeded", "", "", nil},
		{"missing", "succeeded", "codex/gpt-6.1-sol", "", []string{first, `{"Provider":"codex"}`}},
		{"empty", "succeeded", "codex/gpt-6.1-sol", "", []string{first, `{"Provider":"codex","Model":""}`}},
		{"interrupted", "interrupted", "codex/gpt-6-luna", graph.Interrupted, []string{first, last}},
		{"failed", "failed", "codex/gpt-6-luna", graph.ProviderUnavailable, []string{first, last}},
		{"no-provider", "succeeded", "/gpt-6-luna", "", []string{`{"Model":"gpt-6-luna"}`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			at := time.Date(2026, 10, 14, 1, 0, 0, 0, time.UTC)
			run := Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at}
			id, err := s.StartRun(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			for _, payload := range test.responses {
				if err := s.AppendEvent(ctx, id, "model_response", payload, at); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.AppendEvent(ctx, id, "model_request", last, at); err != nil {
				t.Fatal(err)
			}
			if err := s.FinishRun(ctx, id, test.status, test.failure, "", Usage{}, at); err != nil {
				t.Fatal(err)
			}
			runs, err := s.Runs(ctx, ref, nil)
			if err != nil || len(runs) != 1 || runs[0].Model != test.want {
				t.Fatalf("runs=%+v err=%v; want model %q", runs, err, test.want)
			}
			run.Model = test.want
			if run.Model == "" {
				run.Model = "codex/implementer"
			}
			if _, err := s.StartRun(ctx, run); err == nil {
				t.Fatal("input model accepted")
			}
		})
	}
}

func TestStoreRunProgress(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 1, 0, 0, 0, time.UTC)
	for _, ending := range []struct {
		status  string
		failure graph.Failure
	}{{"succeeded", ""}, {"failed", graph.GateFailed}, {"interrupted", graph.Interrupted}} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "gate", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		for _, progress := range []string{`{"step":1}`, `{"step":2,"done":1}`} {
			if err := s.SetRunProgress(ctx, id, progress); err != nil {
				t.Fatal(err)
			}
			run, err := s.LastRun(ctx, ref, "gate")
			if err != nil || run.Progress != progress || run.Status != "running" {
				t.Fatalf("run=%+v err=%v", run, err)
			}
		}
		if err := s.FinishRun(ctx, id, ending.status, ending.failure, "{}", Usage{}, at); err != nil {
			t.Fatal(err)
		}
		if err := s.SetRunProgress(ctx, id, "changed"); err != nil {
			t.Fatal(err)
		}
		run, err := s.LastRun(ctx, ref, "gate")
		if err != nil || run.Progress != `{"step":2,"done":1}` {
			t.Fatalf("closed progress=%+v err=%v", run, err)
		}
	}
	if err := s.SetRunProgress(ctx, 99999, "missing"); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.SetRunProgress(cancelled, 1, "cancelled"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled write: %v", err)
	}
}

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

func TestAttemptRunsCurrentExecution(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		attempt int
		start   int
		runs    []Run
	}{
		{"repeated_attempt", 1, 6, []Run{
			{Stage: "prepare"}, {Stage: "implement"},
			{Stage: "capture", Status: "failed", Failure: graph.MergeConflict, Result: `{"continue":{"kind":"conflict"}}`},
			{Stage: "prepare"}, {Stage: "implement"},
			{Stage: "capture", Status: "failed", Failure: graph.MergeConflict, Result: `{"continue":{"kind":"conflict"}}`},
			{Stage: "prepare"}, {Stage: "implement"},
		}},
		{"interrupted_prepares", 1, 0, []Run{
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare"}, {Stage: "implement"},
		}},
		{"interrupted_after_success", 1, 2, []Run{
			{Stage: "prepare"}, {Stage: "implement"},
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare"}, {Stage: "implement"},
		}},
		{"failed_before_prepare", 1, 1, []Run{
			{Stage: "prepare", Status: "failed", Failure: graph.InternalError}, {Stage: "prepare"},
		}},
		{"running_before_prepare", 1, 1, []Run{
			{Stage: "prepare", Status: "running"}, {Stage: "prepare"},
		}},
		{"no_prepare", 0, 0, []Run{{Stage: "design"}, {Stage: "retro"}}},
		{"empty", 1, 0, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			at := time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)
			var ids []int64
			for _, run := range test.runs {
				id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: test.attempt, Stage: run.Stage, StartedAt: at})
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, id)
				if run.Status == "running" {
					continue
				}
				status := run.Status
				if status == "" {
					status = "succeeded"
				}
				if err := s.FinishRun(ctx, id, status, run.Failure, run.Result, Usage{}, at); err != nil {
					t.Fatal(err)
				}
			}
			all, err := s.Runs(ctx, ref, nil)
			if err != nil || len(all) != len(ids) {
				t.Fatalf("all runs: %+v %v; want %v", all, err, ids)
			}
			for i, run := range all {
				if run.ID != ids[i] {
					t.Fatalf("all runs out of id order: %+v", all)
				}
			}
			got, err := s.Runs(ctx, ref, &test.attempt)
			if err != nil || !reflect.DeepEqual(got, all[test.start:]) {
				t.Fatalf("current runs: %+v %v; want %+v", got, err, all[test.start:])
			}
		})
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
		{"succeeded", ""}, {"interrupted", graph.Interrupted}, {"failed", graph.ProviderUnavailable}, {"failed", graph.CompactionFailed}, {"failed", graph.ConflictUnresolved},
	} {
		want := Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 1, Stage: "gate", StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"}
		id, err := s.StartRun(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		want.ID, want.Status, want.Failure = id, ending.status, ending.failure
		want.FinishedAt, want.Result, want.Usage = at.Add(time.Minute), `{"exit":0}`, Usage{Input: 12, Output: 7, CachedInput: 5}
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

func TestUsageAggregatesByGoalAndTask(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if got, err := s.Usage(ctx, ""); err != nil || len(got) != 0 {
		t.Fatalf("empty usage: %+v, %v", got, err)
	}
	// Insert in reverse order to ensure query ordering is observable. Each goal
	// uses the same task IDs, so cross-goal joins would inflate these totals.
	for _, goal := range []string{"z", "a"} {
		if err := s.AddGoal(ctx, graph.Goal{ID: goal, Title: goal, Spec: "spec"}, []graph.Task{
			{GoalID: goal, ID: "z", Title: "z", Spec: "spec", Status: graph.ReadyStatus},
			{GoalID: goal, ID: "a", Title: "a", Spec: "spec", Status: graph.ReadyStatus},
			{GoalID: goal, ID: "empty", Title: "empty", Spec: "spec", Status: graph.ReadyStatus},
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		goal, task, status string
		usage              Usage
	}{
		{"z", "z", "succeeded", Usage{Input: 20, CachedInput: 12, Output: 8}},
		{"a", "z", "succeeded", Usage{Input: 5, CachedInput: 2, Output: 3}},
		{"a", "a", "failed", Usage{Input: 7, CachedInput: 4, Output: 2}},
		{"a", "z", "failed", Usage{Input: 9, CachedInput: 6, Output: 4}},
		{"a", "z", "running", Usage{}},
	} {
		id, err := s.StartRun(ctx, Run{GoalID: test.goal, TaskID: test.task, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if test.status != "running" {
			var failure graph.Failure
			if test.status == "failed" {
				failure = graph.GateFailed
			}
			if err := s.FinishRun(ctx, id, test.status, failure, "{}", test.usage, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, test := range []struct {
		goal string
		want []UsageRow
	}{
		{"", []UsageRow{
			{ID: "a", Runs: 4, Failed: 2, Input: 21, Cached: 12, Output: 9},
			{ID: "z", Runs: 1, Input: 20, Cached: 12, Output: 8},
		}},
		{"a", []UsageRow{
			{ID: "a", Runs: 1, Failed: 1, Input: 7, Cached: 4, Output: 2},
			{ID: "empty"},
			{ID: "goal-review"},
			{ID: "z", Runs: 3, Failed: 1, Input: 14, Cached: 8, Output: 7},
		}},
		{"z", []UsageRow{{ID: "a"}, {ID: "empty"}, {ID: "goal-review"}, {ID: "z", Runs: 1, Input: 20, Cached: 12, Output: 8}}},
	} {
		got, err := s.Usage(ctx, test.goal)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("usage(%q) = %+v, %v; want %+v", test.goal, got, err, test.want)
		}
	}
	if _, err := s.Usage(ctx, "missing"); err == nil || err.Error() != `goal "missing" not found` {
		t.Fatalf("missing goal: %v", err)
	}
}

func TestUsageRejectsCancelledContext(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, goal := range []string{"", "g"} {
		if _, err := s.Usage(cancelled, goal); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled usage(%q): %v", goal, err)
		}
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
		{"running", "", Usage{}}, {"failed", "unknown", Usage{}}, {"succeeded", graph.GateFailed, Usage{}}, {"succeeded", graph.ConflictUnresolved, Usage{}},
		{"interrupted", "", Usage{}}, {"succeeded", "", Usage{Input: -1}},
		{"succeeded", "", Usage{CachedInput: -1}},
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

func TestUsageHidesIdleBriefGoal(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	wantUsageRows(t, s, "", nil)
	wantUsageRows(t, s, BriefGoal, []UsageRow{{ID: BriefTask}})
	if err := s.AddGoal(ctx, graph.Goal{ID: "idle", Title: "idle", Spec: "spec"}, []graph.Task{
		{GoalID: "idle", ID: "t", Title: "t", Spec: "spec", Status: graph.ReadyStatus},
	}, nil); err != nil {
		t.Fatal(err)
	}
	wantUsageRows(t, s, "", []UsageRow{{ID: "idle"}})
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	if _, err := s.StartRun(ctx, Run{GoalID: BriefGoal, TaskID: BriefTask, Stage: "brief", Round: 1, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	wantUsageRows(t, s, "", []UsageRow{{ID: "idle"}, {ID: BriefGoal, Runs: 1}})
	wantUsageRows(t, s, BriefGoal, []UsageRow{{ID: BriefTask, Runs: 1}})
}

func wantUsageRows(t *testing.T, s *Store, goal string, want []UsageRow) {
	got, err := s.Usage(context.Background(), goal)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("usage(%q) = %+v, %v; want %+v", goal, got, err, want)
	}
}
