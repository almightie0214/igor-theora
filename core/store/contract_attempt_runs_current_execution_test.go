package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptRunsCurrentExecution(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		attempt int
		start   int
		runs    []Run
		notes   map[int]string
	}{
		{name: "repeated_attempt", attempt: 1, start: 6, runs: []Run{
			{Stage: "prepare"}, {Stage: "implement"},
			{Stage: "capture", Status: "failed", Failure: graph.MergeConflict, Result: `{"continue":{"kind":"conflict"}}`},
			{Stage: "prepare"}, {Stage: "implement"},
			{Stage: "capture", Status: "failed", Failure: graph.MergeConflict, Result: `{"continue":{"kind":"conflict"}}`},
			{Stage: "prepare"}, {Stage: "implement"},
		}},
		{name: "interrupted_prepares", attempt: 1, runs: []Run{
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare"}, {Stage: "implement"},
		}},
		{name: "interrupted_after_success", attempt: 1, start: 2, runs: []Run{
			{Stage: "prepare"}, {Stage: "implement"},
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare"}, {Stage: "implement"},
		}},
		{name: "failed_before_prepare", attempt: 1, start: 1, runs: []Run{
			{Stage: "prepare", Status: "failed", Failure: graph.InternalError}, {Stage: "prepare"},
		}},
		{name: "running_before_prepare", attempt: 1, start: 1, runs: []Run{
			{Stage: "prepare", Status: "running"}, {Stage: "prepare"},
		}},
		{name: "no_prepare", runs: []Run{{Stage: "design"}, {Stage: "retro"}}},
		{name: "empty", attempt: 1},
		{name: "reopen_same_number_without_prepare", attempt: 1, start: 2, runs: []Run{
			{Stage: "implement"}, {Stage: "capture", Status: "failed", Failure: graph.EmptyCandidate},
			{Stage: "implement"},
		}, notes: map[int]string{1: "reopen"}},
		{name: "latest_action_other_attempt", attempt: 1, start: 3, runs: []Run{
			{Stage: "implement"}, {Stage: "implement"}, {Stage: "capture", Attempt: 2},
			{Stage: "implement"},
		}, notes: map[int]string{0: "reopen", 2: "reopen"}},
		{name: "interrupted_prepares_after_action", attempt: 1, start: 1, runs: []Run{
			{Stage: "implement"},
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
			{Stage: "prepare"}, {Stage: "implement"},
		}, notes: map[int]string{0: "reopen"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			var ids []int64
			for i, run := range test.runs {
				if run.Attempt == 0 {
					run.Attempt = test.attempt
				}
				id := currentExecutionRun(t, s, ref, run)
				ids = append(ids, id)
				if action := test.notes[i]; action != "" {
					if err := s.AppendEvent(ctx, id, "note", `{"operator_action":{"action":"`+action+`"}}`, designAt()); err != nil {
						t.Fatal(err)
					}
				}
			}
			all, err := s.Runs(ctx, ref, nil)
			if err != nil || len(all) != len(ids) {
				t.Fatalf("all runs: %+v %v; want %v", all, err, ids)
			}
			var want []Run
			for i, run := range all {
				if run.ID != ids[i] {
					t.Fatalf("all runs out of id order: %+v", all)
				}
				if i >= test.start && run.Attempt == test.attempt {
					want = append(want, run)
				}
			}
			got, err := s.Runs(ctx, ref, &test.attempt)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("current runs: %+v %v; want %+v", got, err, want)
			}
		})
	}
	t.Run("reopen_new_connection", checkAttemptRunsReopen)
	t.Run("applied_split_new_connection", checkAttemptRunsSplit)
}

func checkAttemptRunsSplit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "split.sqlite3")
	s, ref := newSplitStore(t, path, false)
	ctx := context.Background()
	currentExecutionRun(t, s, ref, Run{Stage: "prepare", Attempt: 1})
	source, decision := storedSplitChoice(t, s, ref, splitChildren)
	attempt := 1
	before, err := s.Runs(ctx, ref, &attempt)
	if err != nil || len(before) == 0 {
		t.Fatalf("unapplied split retired execution: %+v %v", before, err)
	}
	if err := s.ApplyAttemptSplit(ctx, ref, source, decision, designAt()); err != nil {
		t.Fatal(err)
	}
	reader, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	got, err := reader.Runs(ctx, ref, &attempt)
	if err != nil || len(got) != 0 {
		t.Fatalf("split source still current before prepare: %+v %v", got, err)
	}
	id := currentExecutionRun(t, s, ref, Run{Stage: "prepare", Attempt: 1, Status: "interrupted", Failure: graph.Interrupted})
	currentExecutionRun(t, s, ref, Run{Stage: "prepare", Attempt: 1})
	got, err = reader.Runs(ctx, ref, &attempt)
	if err != nil || len(got) != 2 || got[0].ID != id {
		t.Fatalf("current split execution: %+v %v", got, err)
	}
	all, err := reader.Runs(ctx, ref, nil)
	if err != nil || len(all) != len(before)+2 {
		t.Fatalf("complete history lost: %+v %v", all, err)
	}
}

func currentExecutionRun(t *testing.T, s *Store, ref graph.TaskRef, run Run) int64 {
	ctx := context.Background()
	run.GoalID, run.TaskID = ref.GoalID, ref.ID
	run.StartedAt = time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)
	status, failure, result := run.Status, run.Failure, run.Result
	run.Status, run.Failure, run.Result = "", "", ""
	id, err := s.StartRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if run.Stage == "implement" {
		for kind, payload := range map[string]string{
			"model_response": `{"Provider":"codex","Model":"old-model","Items":[{"type":"message","content":[{"type":"output_text","text":"prior answer"}]}]}`,
			"note":           `{"decision":{"situation":"prior failure","choice":"prior approach","reason":"prior reason"}}`,
		} {
			if err := s.AppendEvent(ctx, id, kind, payload, run.StartedAt); err != nil {
				t.Fatal(err)
			}
		}
	}
	if status != "running" {
		if status == "" {
			status = "succeeded"
		}
		if err := s.FinishRun(ctx, id, status, failure, result, run.StartedAt); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func checkAttemptRunsReopen(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	old := currentExecutionRun(t, s, ref, Run{Stage: "implement", Attempt: 1})
	moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "withdrawn"})
	before, err := s.Events(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Reopen(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	reader, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	attempt := 1
	got, err := reader.Runs(ctx, ref, &attempt)
	if err != nil || len(got) != 0 {
		t.Fatalf("before new run: %+v %v", got, err)
	}
	id := currentExecutionRun(t, s, ref, Run{Stage: "prepare", Attempt: 1, Status: "interrupted", Failure: graph.Interrupted})
	currentExecutionRun(t, s, ref, Run{Stage: "prepare", Attempt: 1})
	got, err = reader.Runs(ctx, ref, &attempt)
	if err != nil || len(got) != 2 || got[0].ID != id {
		t.Fatalf("after new run: %+v %v", got, err)
	}
	all, err := reader.Runs(ctx, ref, nil)
	if err != nil || len(all) != 3 || all[0].ID != old {
		t.Fatalf("complete history: %+v %v", all, err)
	}
	events, err := reader.Events(ctx, old)
	if err != nil || len(events) != len(before)+1 || !reflect.DeepEqual(events[:len(before)], before) {
		t.Fatalf("old response and decision retained with reopen note: %+v %v", events, err)
	}
}
