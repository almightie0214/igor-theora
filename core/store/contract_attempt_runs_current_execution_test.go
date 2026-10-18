package store

import (
	"context"
	"github.com/almightie0214/igor-theora/core/graph"
	"reflect"
	"testing"
	"time"
)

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
