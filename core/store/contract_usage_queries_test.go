package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "theora-test-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func TestUsageQueries(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"UsageAggregatesByGoalAndTask", checkUsageAggregatesByGoalAndTask},
		{"UsageAttributesLaneTokens", checkUsageAttributesLaneTokens},
		{"UsageAttributesAdvisorTokens", checkUsageAttributesAdvisorTokens},
		{"UsageAfterFinish", checkUsageAfterFinish},
		{"StoppedCheckExcludedFromFailed", checkUsageStoppedCheck},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkUsageAggregatesByGoalAndTask(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if got, err := s.Usage(ctx, ""); err != nil || len(got) != 0 {
		t.Fatalf("empty usage: %+v, %v", got, err)
	}
	for _, title := range []string{"z", "a"} {
		if err := s.AddGoal(ctx, graph.Goal{Title: title, Spec: "spec"}, []graph.Task{
			{Title: "z", Spec: "spec", Status: graph.ReadyStatus},
			{Title: "a", Spec: "spec", Status: graph.ReadyStatus},
			{Title: "empty", Spec: "spec", Status: graph.ReadyStatus},
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	seedUsageAggregation(t, s, at)
	for _, test := range []struct {
		goal string
		want []UsageRow
	}{
		{"", []UsageRow{
			{ID: "G-1", Runs: 1, Input: 20, Cached: 12, Output: 8},
			{ID: "G-2", Runs: 4, Failed: 2, Input: 21, Cached: 12, Output: 9},
		}},
		{"G-2", []UsageRow{
			{ID: "T-5", Runs: 3, Failed: 1, Input: 14, Cached: 8, Output: 7},
			{ID: "T-6", Runs: 1, Failed: 1, Input: 7, Cached: 4, Output: 2},
			{ID: "T-7"},
			{ID: "T-8"},
		}},
		{"G-1", []UsageRow{{ID: "T-1", Runs: 1, Input: 20, Cached: 12, Output: 8}, {ID: "T-2"}, {ID: "T-3"}, {ID: "T-4"}}},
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

func checkUsageStoppedCheck(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{Title: "g", Spec: "s"}, []graph.Task{
		{Title: "a", Spec: "s", Status: graph.ReadyStatus},
	}, nil); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	for _, failure := range []graph.Failure{graph.GateFailed, graph.StoppedCheck} {
		id, err := s.StartRun(ctx, Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "gate", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "failed", failure, "{}", at.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Usage(ctx, "G-1")
	if err != nil || len(got) != 1 || got[0].Runs != 2 || got[0].Failed != 1 {
		t.Fatalf("usage with stopped_check = %+v, %v; want runs=2 failed=1", got, err)
	}
}

func seedUsageAggregation(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	for _, test := range []struct {
		goal, task, status, stage string
		usage                     Usage
	}{
		{"G-1", "T-1", "succeeded", "retro", Usage{Input: 20, CachedInput: 12, Output: 8}},
		{"G-2", "T-5", "succeeded", "implement", Usage{Input: 5, CachedInput: 2, Output: 3}},
		{"G-2", "T-6", "failed", "implement", Usage{Input: 7, CachedInput: 4, Output: 2}},
		{"G-2", "T-5", "failed", "implement", Usage{Input: 9, CachedInput: 6, Output: 4}},
		{"G-2", "T-5", "running", "implement", Usage{}},
	} {
		id, err := s.StartRun(ctx, Run{GoalID: test.goal, TaskID: test.task, Attempt: 1, Round: 1, Stage: test.stage, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if test.status != "running" {
			var failure graph.Failure
			if test.status == "failed" {
				failure = graph.GateFailed
			}
			if err := s.FinishRun(ctx, id, test.status, failure, "{}", at); err != nil {
				t.Fatal(err)
			}
		}
		recordUsage(t, s, id, test.usage, at)
	}
}

// A model call is one usage row, so each fixture call records its tokens there.
func recordUsage(t *testing.T, s *Store, runID int64, usage Usage, at time.Time) {
	t.Helper()
	if usage == (Usage{}) {
		return
	}
	payload := fmt.Sprintf(`{"Provider":"codex","Model":"m","Usage":{"Input":%d,"CachedInput":%d,"Output":%d,"Known":{"Input":true,"CachedInput":true,"Output":true}}}`,
		usage.Input, usage.CachedInput, usage.Output)
	if err := s.AppendEvent(context.Background(), runID, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
}

func checkUsageAfterFinish(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	for i, status := range []string{"succeeded", "failed", "interrupted"} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: i + 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		failure := map[string]graph.Failure{"failed": graph.GateFailed, "interrupted": graph.Interrupted}[status]
		if err := s.FinishRun(ctx, id, status, failure, "{}", at); err != nil {
			t.Fatal(err)
		}
		recordUsage(t, s, id, Usage{Input: 10, CachedInput: 4, Output: 2}, at)
		for range 2 {
			if err := s.AppendEvent(ctx, id, "model_response", `{"Provider":"claude","Model":"m","Usage":{"Input":3,"CachedInput":2,"Output":1,"Known":{"Input":true,"CachedInput":true,"Output":true}}}`, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", "{}", at); !errors.Is(err, ErrRunAlreadyFinished) {
			t.Fatalf("second finish: %v", err)
		}
		run, err := s.LastRun(ctx, ref, "implement")
		if err != nil || run.Status != status {
			t.Fatalf("finished usage: %+v %v", run, err)
		}
	}
	checkFinishedUsageTotals(t, s, at)
}

func checkFinishedUsageTotals(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	wantUsageRows(t, s, "", []UsageRow{{ID: "G-1", Runs: 3, Failed: 1, Input: 48, Cached: 24, Output: 12}})
	wantUsageRows(t, s, "G-1", []UsageRow{{ID: "T-1", Runs: 3, Failed: 1, Input: 48, Cached: 24, Output: 12}, {ID: "T-2"}, {ID: "T-3"}})
	rows, err := s.AttemptLedger(ctx, at, at.Add(time.Hour))
	if err != nil || len(rows) != 1 || rows[0].Implement != (Usage{Input: 48, CachedInput: 24, Output: 12}) {
		t.Fatalf("attempt usage: %+v %v", rows, err)
	}
}

func checkUsageAttributesLaneTokens(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	parent, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, parent, "failed", graph.GateFailed, "{}", at); err != nil {
		t.Fatal(err)
	}
	recordUsage(t, s, parent, Usage{Input: 10, CachedInput: 4, Output: 2}, at)
	for i, usage := range []Usage{{Input: 20, CachedInput: 12, Output: 3}, {Input: 30, CachedInput: 18, Output: 5}} {
		id, err := s.StartRun(ctx, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: parent, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		status, failure := "succeeded", graph.Failure("")
		if i == 1 {
			status, failure = "failed", graph.NoProgress
		}
		if err := s.FinishRun(ctx, id, status, failure, "{}", at); err != nil {
			t.Fatal(err)
		}
		recordUsage(t, s, id, usage, at)
	}
	if err := s.AddGoal(ctx, graph.Goal{Title: "idle", Spec: "spec"}, []graph.Task{{Title: "t", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	wantUsageRows(t, s, "", []UsageRow{{ID: "G-1", Runs: 1, Failed: 1, Input: 60, Cached: 34, Output: 10}, {ID: "G-2"}})
	wantUsageRows(t, s, "G-1", []UsageRow{{ID: "T-1", Runs: 1, Failed: 1, Input: 60, Cached: 34, Output: 10}, {ID: "T-2"}, {ID: "T-3"}})
	wantUsageRows(t, s, LanesGoal, []UsageRow{{ID: LanesTask}})
}

func wantUsageRows(t *testing.T, s *Store, goal string, want []UsageRow) {
	got, err := s.Usage(context.Background(), goal)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("usage(%q) = %+v, %v; want %+v", goal, got, err, want)
	}
}

func noticePastBrief(t *testing.T, s *Store) {
	_, err := s.db.Exec(noticeBriefRows)
	designError(t, err, nil)
}

const noticeBriefRows = `INSERT INTO goals(id,title,spec,seq,created_at) VALUES('G-11','Telegram briefings','Reserved for brief runs',11,'2026-01-01T00:00:00Z') ON CONFLICT(id) DO NOTHING;
 INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at) VALUES('G-11','T-12','Telegram briefings','Reserved for brief runs','blocked','closed: reserved for brief runs',12,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z') ON CONFLICT(goal_id,id) DO NOTHING`
