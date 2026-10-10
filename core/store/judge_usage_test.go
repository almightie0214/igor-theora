package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestJudgeUsageRows(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Date(2026, 10, 10, 23, 30, 0, 0, time.FixedZone("KST", 9*3600))
	rows := []JudgeUsage{
		// 2026-10-10T14:30Z: today and this month in UTC, despite the local zone.
		{At: now, Purpose: "relevant_files", GoalID: "g", TaskID: "a", RunID: 7, Model: "jev", Requests: 3, InputTokens: 1000, OutputTokens: 5},
		{At: now.Add(-24 * time.Hour), Purpose: "curator", GoalID: "g", TaskID: "b", Model: "jev", Requests: 1, InputTokens: 200, Error: "judge HTTP 429: busy"},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), Purpose: "relevant_files", GoalID: "h", TaskID: "a", RunID: 9, Model: "jev", Requests: 2, InputTokens: 30, OutputTokens: 1},
	}
	for _, row := range rows {
		if err := s.AddJudgeUsage(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddJudgeUsage(ctx, JudgeUsage{At: now, Purpose: "review", GoalID: "g", TaskID: "a", Model: "jev"}); err == nil {
		t.Fatal("purpose CHECK accepted review")
	}
	var run any
	var errText string
	if err := s.db.QueryRow("SELECT run_id,error FROM judge_usage WHERE purpose='curator'").Scan(&run, &errText); err != nil || run != nil || errText != "judge HTTP 429: busy" {
		t.Fatalf("curator row: %v %q %v", run, errText, err)
	}
	checkJudgeSums(t, s, now)
}

func checkJudgeSums(t *testing.T, s *Store, now time.Time) {
	ctx := context.Background()
	totals, err := s.JudgeTotals(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := JudgeTotals{Today: JudgeTotal{3, 1000, 5}, Month: JudgeTotal{4, 1200, 5}, All: JudgeTotal{6, 1230, 6}}
	if totals != want {
		t.Fatalf("totals = %+v; want %+v", totals, want)
	}
	goals, err := s.JudgeUsageBy(ctx, "")
	if err != nil || !reflect.DeepEqual(goals, map[string]JudgeTotal{"g": {4, 1200, 5}, "h": {2, 30, 1}}) {
		t.Fatalf("goals = %+v, %v", goals, err)
	}
	tasks, err := s.JudgeUsageBy(ctx, "g")
	if err != nil || !reflect.DeepEqual(tasks, map[string]JudgeTotal{"a": {3, 1000, 5}, "b": {1, 200, 0}}) {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	empty, err := s.JudgeTotals(ctx, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || empty.Today != (JudgeTotal{}) || empty.Month != (JudgeTotal{}) || empty.All != want.All {
		t.Fatalf("next year totals = %+v, %v", empty, err)
	}
}
