package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestJudgeUsage(t *testing.T) {
	t.Run("AssistantReviewFresh", judgeUsageAssistantReviewFresh)
	t.Run("SourceTotals", judgeUsageSourceTotals)
}

func judgeUsageAssistantReviewFresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Date(2026, 10, 10, 23, 30, 0, 0, time.FixedZone("KST", 9*3600))
	// Unreported requests count toward requests but not token or cost sums.
	for _, call := range []JudgeCall{
		// Today and this month in UTC, despite the local zone.
		{At: now, Purpose: "relevant_files", GoalID: "g", TaskID: "a", Provider: "typesafe", Model: "jev", Input: new(int64(1000)), Output: new(int64(5)), EstimatedUSD: new(.5)},
		{At: now, Purpose: "curator", GoalID: "g", TaskID: "b", Provider: "local", Model: "jev", Status: "failed"},
		{At: now, Purpose: "assistant_review", GoalID: "g", TaskID: "a", Provider: "typesafe", Model: "jev", Input: new(int64(500)), Output: new(int64(10)), EstimatedUSD: new(.25)},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), Purpose: "relevant_files", GoalID: "h", TaskID: "a", Provider: "typesafe", Model: "jev", Input: new(int64(30)), Output: new(int64(1)), EstimatedUSD: new(3.)},
	} {
		if err := s.AddJudgeCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	checkJudgeSums(t, s, now)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkJudgeSums(t, s, now)
}

// TypeSafe follows the provider column; each request counts once.
func judgeUsageSourceTotals(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Date(2026, 10, 10, 23, 30, 0, 0, time.FixedZone("KST", 9*3600))
	// TypeSafe follows the provider column; each request counts once. A local server
	// keeps provider "local", which is what the writer records for it.
	for _, call := range []JudgeCall{
		{At: now, GoalID: "g", TaskID: "a", Provider: "typesafe", Model: "jev-preview", Input: new(int64(10)), Output: new(int64(1))},
		{At: now, GoalID: "g", TaskID: "b", Provider: "typesafe", Model: "jev-latest", Input: new(int64(10)), Output: new(int64(1))},
		{At: now, GoalID: "g", TaskID: "b", Provider: "typesafe", Model: "jev-latest", Input: new(int64(10)), Output: new(int64(1))},
		{At: now, GoalID: "h", TaskID: "a", Provider: "local", Model: "laya", Input: new(int64(10)), Output: new(int64(1))},
		{At: now, GoalID: "h", TaskID: "a", Provider: "local", Model: "laya", Input: new(int64(10)), Output: new(int64(1))},
		{At: now, GoalID: "h", TaskID: "a", Provider: "local", Model: "laya", Input: new(int64(10)), Output: new(int64(1))},
		{At: now.Add(-24 * time.Hour), GoalID: "g", TaskID: "a", Provider: "codex", Model: "gpt-6-luna", Input: new(int64(10)), Output: new(int64(1))},
		{At: now.Add(-24 * time.Hour), GoalID: "g", TaskID: "a", Provider: "codex", Model: "gpt-6-luna", Input: new(int64(10)), Output: new(int64(1))},
		{At: now.Add(-24 * time.Hour), GoalID: "g", TaskID: "a", Provider: "codex", Model: "gpt-6-luna", Input: new(int64(10)), Output: new(int64(1))},
		{At: now.Add(-24 * time.Hour), GoalID: "g", TaskID: "a", Provider: "codex", Model: "gpt-6-luna", Input: new(int64(10)), Output: new(int64(1))},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), GoalID: "h", TaskID: "b", Provider: "typesafe", Model: "jev-preview", Input: new(int64(10)), Output: new(int64(1))},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), GoalID: "h", TaskID: "b", Provider: "typesafe", Model: "jev-preview", Input: new(int64(10)), Output: new(int64(1))},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), GoalID: "h", TaskID: "b", Provider: "typesafe", Model: "jev-preview", Input: new(int64(10)), Output: new(int64(1))},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), GoalID: "h", TaskID: "b", Provider: "typesafe", Model: "jev-preview", Input: new(int64(10)), Output: new(int64(1))},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), GoalID: "h", TaskID: "b", Provider: "typesafe", Model: "jev-preview", Input: new(int64(10)), Output: new(int64(1))},
		{At: now, GoalID: "g", TaskID: "c", Provider: "local", Model: "laya", Status: "failed"},
		{At: now, GoalID: "g", TaskID: "d", Provider: "coral", Model: "deepseek", Status: "failed"},
		{At: now, GoalID: "h", TaskID: "c", Provider: "typesafe", Model: "jev-preview", Status: "failed"},
	} {
		call.Purpose = "lessons"
		if err := s.AddJudgeCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	totals, err := s.JudgeTotals(ctx, now)
	want := JudgeTotals{Today: JudgeTotal{9, 60, 6, 30, 4}, Month: JudgeTotal{13, 100, 10, 30, 4}, All: JudgeTotal{18, 150, 15, 80, 9}}
	if err != nil || totals != want {
		t.Fatalf("totals = %+v, %v; want %+v", totals, err, want)
	}
	for _, tc := range []struct {
		goal string
		want map[string]JudgeTotal
	}{
		{"", map[string]JudgeTotal{"g": {9, 70, 7, 30, 3}, "h": {9, 80, 8, 50, 6}}},
		{"g", map[string]JudgeTotal{"a": {5, 50, 5, 10, 1}, "b": {2, 20, 2, 20, 2}, "c": {1, 0, 0, 0, 0}, "d": {1, 0, 0, 0, 0}}},
		{"h", map[string]JudgeTotal{"a": {3, 30, 3, 0, 0}, "b": {5, 50, 5, 50, 5}, "c": {1, 0, 0, 0, 1}}},
	} {
		got, err := s.JudgeUsageBy(ctx, tc.goal)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("goal %q totals = %+v, %v; want %+v", tc.goal, got, err, tc.want)
		}
	}
}

func checkJudgeSums(t *testing.T, s *Store, now time.Time) {
	ctx := context.Background()
	cost, err := s.JudgeMonthUSD(ctx, now)
	if err != nil || cost != .75 {
		t.Fatalf("month cost = %v, %v; want .75", cost, err)
	}
	totals, err := s.JudgeTotals(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := JudgeTotals{Today: JudgeTotal{3, 1500, 15, 1500, 2}, Month: JudgeTotal{3, 1500, 15, 1500, 2}, All: JudgeTotal{4, 1530, 16, 1530, 3}}
	if totals != want {
		t.Fatalf("totals = %+v; want %+v", totals, want)
	}
	goals, err := s.JudgeUsageBy(ctx, "")
	if err != nil || !reflect.DeepEqual(goals, map[string]JudgeTotal{"g": {3, 1500, 15, 1500, 2}, "h": {1, 30, 1, 30, 1}}) {
		t.Fatalf("goals = %+v, %v", goals, err)
	}
	tasks, err := s.JudgeUsageBy(ctx, "g")
	if err != nil || !reflect.DeepEqual(tasks, map[string]JudgeTotal{"a": {2, 1500, 15, 1500, 2}, "b": {1, 0, 0, 0, 0}}) {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	empty, err := s.JudgeTotals(ctx, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || empty.Today != (JudgeTotal{}) || empty.Month != (JudgeTotal{}) || empty.All != want.All {
		t.Fatalf("next year totals = %+v, %v", empty, err)
	}
}
