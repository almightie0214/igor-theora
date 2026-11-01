package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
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
		{"UsageHidesIdleBriefGoal", checkUsageHidesIdleBriefGoal},
		{"UsageAttributesLaneTokens", checkUsageAttributesLaneTokens},
		{"UsageAttributesAdvisorTokens", checkUsageAttributesAdvisorTokens},
		{"StoreCacheStats", checkStoreCacheStats},
		{"UsageAfterFinish", checkUsageAfterFinish},
		{"UsageAdditionRejectsInvalid", checkUsageAdditionRejectsInvalid},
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
	// Insert in reverse order so query ordering is observable. Each goal reuses task IDs, so a cross-goal join would inflate these totals.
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
	seedUsageAggregation(t, s, at)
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

func seedUsageAggregation(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	for _, test := range []struct {
		goal, task, status, stage string
		usage                     Usage
	}{
		{"z", "z", "succeeded", "maestro", Usage{Input: 20, CachedInput: 12, Output: 8}},
		{"a", "z", "succeeded", "implement", Usage{Input: 5, CachedInput: 2, Output: 3}},
		{"a", "a", "failed", "implement", Usage{Input: 7, CachedInput: 4, Output: 2}},
		{"a", "z", "failed", "implement", Usage{Input: 9, CachedInput: 6, Output: 4}},
		{"a", "z", "running", "implement", Usage{}},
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
			if err := s.FinishRun(ctx, id, test.status, failure, "{}", test.usage, at); err != nil {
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
		if err := s.FinishRun(ctx, id, status, failure, "{}", Usage{Input: 10, CachedInput: 4, Output: 2}, at); err != nil {
			t.Fatal(err)
		}
		recordUsage(t, s, id, Usage{Input: 10, CachedInput: 4, Output: 2}, at)
		for range 2 {
			if err := s.AppendEvent(ctx, id, "model_response", `{"Provider":"claude","Model":"m","Refresh":true,"Usage":{"Input":3,"CachedInput":2,"Output":1,"Known":{"Input":true,"CachedInput":true,"Output":true}}}`, at); err != nil {
				t.Fatal(err)
			}
			if err := s.AddRunUsage(ctx, id, Usage{Input: 3, CachedInput: 2, Output: 1}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", "{}", Usage{}, at); !errors.Is(err, ErrRunAlreadyFinished) {
			t.Fatalf("second finish: %v", err)
		}
		run, err := s.LastRun(ctx, ref, "implement")
		if err != nil || run.Usage != (Usage{Input: 16, CachedInput: 8, Output: 4}) || run.Status != status {
			t.Fatalf("finished usage: %+v %v", run, err)
		}
	}
	checkFinishedUsageTotals(t, s, at)
}

func checkFinishedUsageTotals(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	wantUsageRows(t, s, "", []UsageRow{{ID: "g", Runs: 3, Failed: 1, Input: 48, Cached: 24, Output: 12}})
	wantUsageRows(t, s, "g", []UsageRow{{ID: "a", Runs: 3, Failed: 1, Input: 48, Cached: 24, Output: 12}, {ID: "b"}, {ID: "goal-review"}})
	rows, err := s.AttemptLedger(ctx, at, at.Add(time.Hour))
	if err != nil || len(rows) != 1 || rows[0].Implement != (Usage{Input: 48, CachedInput: 24, Output: 12}) {
		t.Fatalf("attempt usage: %+v %v", rows, err)
	}
}

func checkUsageAdditionRejectsInvalid(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []int64{id, id + 1} {
		if err := s.AddRunUsage(ctx, target, Usage{Input: 1}); err == nil {
			t.Fatalf("accepted missing or open run %d", target)
		}
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", "{}", Usage{Input: 5, CachedInput: 2, Output: 1}, at); err != nil {
		t.Fatal(err)
	}
	for _, usage := range []Usage{{Input: -1}, {CachedInput: -1}, {Output: -1}} {
		if err := s.AddRunUsage(ctx, id, usage); err == nil {
			t.Fatalf("accepted negative usage: %+v", usage)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.AddRunUsage(canceled, id, Usage{Input: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled addition: %v", err)
	}
	run, err := s.LastRun(ctx, ref, "implement")
	if err != nil || run.Usage != (Usage{Input: 5, CachedInput: 2, Output: 1}) {
		t.Fatalf("invalid additions changed usage: %+v %v", run, err)
	}
}

func checkUsageHidesIdleBriefGoal(t *testing.T) {
	s := newStore(t)
	noticePastBrief(t, s)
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

func checkUsageAttributesLaneTokens(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	parent, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, parent, "failed", graph.GateFailed, "{}", Usage{Input: 10, CachedInput: 4, Output: 2}, at); err != nil {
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
		if err := s.FinishRun(ctx, id, status, failure, "{}", usage, at); err != nil {
			t.Fatal(err)
		}
		recordUsage(t, s, id, usage, at)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "idle", Title: "idle", Spec: "spec"}, []graph.Task{{GoalID: "idle", ID: "t", Title: "t", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	wantUsageRows(t, s, "", []UsageRow{{ID: "g", Runs: 1, Failed: 1, Input: 60, Cached: 34, Output: 10}, {ID: "idle"}})
	wantUsageRows(t, s, "g", []UsageRow{{ID: "a", Runs: 1, Failed: 1, Input: 60, Cached: 34, Output: 10}, {ID: "b"}, {ID: "goal-review"}})
	wantUsageRows(t, s, LanesGoal, []UsageRow{{ID: LanesTask}})
}

func checkStoreCacheStats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	day := func(offset int) time.Time { return time.Date(2026, 10, 8+offset, 0, 0, 0, 0, time.UTC) }
	if report, err := s.CacheStats(ctx, day(-1)); err != nil || len(report.Rows) != 0 || !report.Since.IsZero() {
		t.Fatalf("empty cache: %+v %v", report, err)
	}
	seedCacheRuns(t, s, ctx, day)
	want := []CacheRow{
		{ID: "claude/m", Counts: map[string]int64{"prefix": 1, "target": 1, "gap_5_60": 1, "gap_60": 1, "hit_5_60": 1, "hit_60": 1, "compaction": 1, "input": 80, "cached": 32, "write": 8, "reinput": 30, "ka_reads": 1, "ka_input": 11, "ka_cached": 9, "ka_write": 2, "ka_kept_tokens": 4}},
		{ID: "claude/n", Counts: map[string]int64{"unknown": 1, "input": 10, "cached": 4, "write": 1, "reinput": 6}},
		{ID: "codex/u", Counts: map[string]int64{"input": 20, "cached": 9, "write": 2}},
		{ID: "codex/zero", Counts: map[string]int64{"input": 0, "cached": 0, "write": 0}},
	}
	checkCacheReport(t, s, ctx, day(0), day(0), want)
	checkCacheReport(t, s, ctx, day(3), day(0), want[1:])
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.CacheStats(canceled, day(0)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	checkCacheReport(t, s, ctx, day(0), day(0), want)
	checkCacheReport(t, s, ctx, day(20), day(0), []CacheRow{})
}

func checkCacheReport(t *testing.T, s *Store, ctx context.Context, since, start time.Time, want []CacheRow) {
	report, err := s.CacheStats(ctx, since)
	if err != nil || !report.Since.Equal(start) || !reflect.DeepEqual(report.Rows, want) {
		t.Fatalf("cache rows since %v: %+v %v", since, report, err)
	}
}

func seedCacheRuns(t *testing.T, s *Store, ctx context.Context, day func(int) time.Time) {
	ref := addTasks(t, s)
	// A record without usage carries no cost, so it enters neither the rows nor the start.
	startCacheRun(t, s, ctx, ref, 20, day(-10), cachePayload(t, storeCacheCall{model: "old", result: "prefix", noUsage: true}))
	checkCacheReport(t, s, ctx, day(-20), time.Time{}, []CacheRow{})
	for index, call := range []struct {
		at  time.Time
		arg storeCacheCall
	}{
		{day(0), storeCacheCall{model: "m", result: "prefix"}},
		{day(1), storeCacheCall{model: "m", result: "hit_5_60"}},
		{day(2), storeCacheCall{model: "m"}},
		{day(3), storeCacheCall{model: "n", result: "unknown"}},
		{day(4), storeCacheCall{provider: "codex", model: "m", noUsage: true}},
		{day(4), storeCacheCall{provider: "codex", model: "zero", counts: true}},
		{day(4), storeCacheCall{provider: "codex", model: "u", counts: true, input: 20, cached: 9, write: 1, hour: 1}},
		{day(1), storeCacheCall{model: "m", result: "compaction"}},
	} {
		startCacheRun(t, s, ctx, ref, index+1, call.at, cachePayload(t, call.arg))
	}
	second, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 9, Stage: "implement", StartedAt: day(1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []storeCacheCall{
		{model: "m", result: "gap_5_60"}, {model: "m", result: "gap_60"}, {model: "m", result: "target"},
		// The response that kept its prompt alive records the cached tokens it reused.
		{model: "m", result: "hit_60", kept: true},
		{model: "m", refresh: true, counts: true, input: 11, cached: 9, write: 1, hour: 1},
	} {
		if err := s.AppendEvent(ctx, second, "model_response", cachePayload(t, arg), day(1)); err != nil {
			t.Fatal(err)
		}
	}
}

// One model call is one usage row: the provider's counts, the cache result it judged, and
// the refresh flag that kept its prompt alive.
type storeCacheCall struct {
	provider, model, result string
	input, cached, write    int64
	hour                    int64
	counts                  bool
	kept, refresh, noUsage  bool
}

func cachePayload(t *testing.T, call storeCacheCall) string {
	t.Helper()
	if call.provider == "" {
		call.provider = "claude"
	}
	if !call.counts {
		call.input, call.cached, call.write = 10, 4, 1
	}
	payload := map[string]any{"Provider": call.provider, "Model": call.model}
	if !call.noUsage {
		payload["Usage"] = map[string]any{"Input": call.input, "CachedInput": call.cached, "CacheWrite5m": call.write, "CacheWrite1h": call.hour,
			"Known": map[string]bool{"Input": true, "CachedInput": true, "CacheWrite5m": true, "CacheWrite1h": true}}
	}
	if cache := map[string]any{}; call.result != "" || call.kept {
		if call.result != "" {
			cache["Result"] = call.result
		}
		if call.kept {
			cache["Kept"] = true
		}
		payload["Cache"] = cache
	}
	if call.refresh {
		payload["Refresh"] = true
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func startCacheRun(t *testing.T, s *Store, ctx context.Context, ref graph.TaskRef, round int, at time.Time, payload string) {
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: round, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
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

const noticeBriefRows = `INSERT INTO goals(id,title,spec,created_at) VALUES('theora-briefer','Telegram briefings','Reserved for brief runs','2026-01-01T00:00:00Z') ON CONFLICT(id) DO NOTHING;
 INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES('theora-briefer','briefer','Telegram briefings','Reserved for brief runs','blocked','closed: reserved for brief runs','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z') ON CONFLICT(goal_id,id) DO NOTHING`
