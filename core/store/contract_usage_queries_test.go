package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestUsageQueries(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"UsageAggregatesByGoalAndTask", checkUsageAggregatesByGoalAndTask},
		{"StoreModelUsage", checkStoreModelUsage},
		{"UsageHidesIdleBriefGoal", checkUsageHidesIdleBriefGoal},
		{"UsageAttributesLaneTokens", checkUsageAttributesLaneTokens},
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

func checkStoreModelUsage(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	samples := []struct{ kind, payload string }{
		{"model_response", `{"Provider":"codex","Model":"m","Account":"codex","Usage":{"Input":100,"CachedInput":70,"Output":5},"Tried":[{"Provider":"xai","Model":"m","Account":"xai","Usage":{"Input":40,"CachedInput":10,"Output":2}}]}`},
		{"model_response", `{"Provider":"codex","Model":"m","Account":"codex-2","Usage":{"Input":20,"CachedInput":10,"Output":3}}`},
		{"model_response", `{"Usage":{"Input":7,"CachedInput":2,"Output":1}}`},
		{"note", `{"provider_tried":[{"Provider":"xai","Model":"m","Account":"xai-2","Usage":{"Input":10,"CachedInput":0,"Output":1}},{"Provider":"codex","Model":"n","Usage":{"Input":5,"Output":2}}]}`},
		{"note", `{"other":"not usage"}`},
		{"model_request", `{"Provider":"codex","Model":"ignored"}`},
	}
	for _, sample := range samples {
		if err := s.AppendEvent(ctx, id, sample.kind, sample.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ModelUsage(ctx)
	want := []ModelUsageRow{{ID: "codex/m", Responses: 2, Input: 120, Cached: 80, Output: 8}, {ID: "codex/n", Responses: 1, Input: 5, Output: 2}, {ID: "xai/m", Responses: 2, Input: 50, Cached: 10, Output: 3}, {ID: "기록 전", Input: 7, Cached: 2, Output: 1}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("usage: %+v %v", rows, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.ModelUsage(canceled); !errors.Is(err, context.Canceled) {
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
		for range 2 {
			if err := s.AppendEvent(ctx, id, "model_response", `{"Provider":"claude","Model":"m","Refresh":true,"Usage":{"Input":3,"CachedInput":2,"Output":1}}`, at); err != nil {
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
	models, err := s.ModelUsage(ctx)
	if err != nil || !reflect.DeepEqual(models, []ModelUsageRow{{ID: "claude/m", Responses: 6, Input: 18, Cached: 12, Output: 6}}) {
		t.Fatalf("model usage counted by events only: %+v %v", models, err)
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
		{ID: "claude/1h", Counts: map[string]int64{"follows": 7, "prefix": 1, "target": 1, "gap_5_60": 1, "gap_60": 1, "hit_5_60": 1, "hit_60": 1}},
		{ID: "claude/5m", Counts: map[string]int64{"follows": 1, "unknown": 1}},
	}
	checkCacheReport(t, s, ctx, day(0), day(0), want)
	// Only the period's runs are summed, but the aggregation start stays the
	// earliest recorded run start.
	checkCacheReport(t, s, ctx, day(3), day(0), want[1:])
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.CacheStats(canceled, day(0)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// Reopening keeps the accumulated rows and leaves the trigger in place.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	checkCacheReport(t, s, ctx, day(0), day(0), want)
	t.Run("rebuilt runs keep cache", func(t *testing.T) { checkCacheAcrossRunsRebuild(t, ctx) })
}

// checkCacheAcrossRunsRebuild proves a rebuilt runs table keeps the cache
// column and the trigger accumulates on the rebuilt rows afterwards.
func checkCacheAcrossRunsRebuild(t *testing.T, ctx context.Context) {
	path := filepath.Join(t.TempDir(), "cache.sqlite3")
	s := runsStoreWithDefinition(t, path, "native", strings.Replace(schema, ",'release'", "", 1))
	ref := addTasks(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// This open rebuilds the runs table for the missing stage, so the column and
	// the trigger must both come back with it.
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "model_response", cachePayload("prefix", "1h"), at); err != nil {
		t.Fatal(err)
	}
	checkCacheReport(t, s, ctx, at, at, []CacheRow{{ID: "claude/1h", Counts: map[string]int64{"follows": 1, "prefix": 1}}})
	if err := s.AppendEvent(ctx, id, "model_response", cachePayload("target", "1h"), at); err != nil {
		t.Fatal(err)
	}
	checkCacheReport(t, s, ctx, at, at, []CacheRow{{ID: "claude/1h", Counts: map[string]int64{"follows": 2, "prefix": 1, "target": 1}}})
}

func checkCacheReport(t *testing.T, s *Store, ctx context.Context, since, start time.Time, want []CacheRow) {
	report, err := s.CacheStats(ctx, since)
	if err != nil || !report.Since.Equal(start) || !reflect.DeepEqual(report.Rows, want) {
		t.Fatalf("cache rows since %v: %+v %v", since, report, err)
	}
}

// seedCacheRuns records one response per run, plus four in a single run. The
// trigger accumulates into the run row that just received the event.
func seedCacheRuns(t *testing.T, s *Store, ctx context.Context, day func(int) time.Time) {
	ref := addTasks(t, s)
	for index, sample := range []struct {
		at      time.Time
		payload string
	}{
		{day(0), cachePayload("prefix", "1h")},
		{day(1), cachePayload("hit_5_60", "1h")},
		{day(2), cachePayload("", "1h")},
		{day(3), cachePayload("unknown", "5m")},
		{day(4), `{"Provider":"codex","Model":"m"}`},
	} {
		startCacheRun(t, s, ctx, ref, index+1, sample.at, sample.payload)
	}
	second, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 9, Stage: "implement", StartedAt: day(1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []string{"gap_5_60", "gap_60", "target", "hit_60"} {
		if err := s.AppendEvent(ctx, second, "model_response", cachePayload(result, "1h"), day(1)); err != nil {
			t.Fatal(err)
		}
	}
}

func cachePayload(result, ttl string) string {
	return fmt.Sprintf(`{"Provider":"claude","Model":"m","Cache":{"Result":%q,"GapSeconds":30,"TTL":%q}}`, result, ttl)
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
