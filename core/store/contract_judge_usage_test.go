package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestJudgeUsage(t *testing.T) {
	t.Run("AssistantReviewFresh", judgeUsageAssistantReviewFresh)
	t.Run("AssistantReviewExisting", judgeUsageAssistantReviewExisting)
	t.Run("AssistantReviewInvalidPurpose", judgeUsageAssistantReviewInvalidPurpose)
	t.Run("MemoryPurpose", judgeUsageMemoryPurpose)
	t.Run("SourceTotals", judgeUsageSourceTotals)
}

func judgeUsageMemoryPurpose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE judge_usage (id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL, purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator','lessons','assistant_detect','assistant_review')), goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL, requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, error TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 10, 14, 30, 0, 0, time.UTC)
	if _, err := db.Exec(`INSERT INTO judge_usage(at,purpose,goal_id,task_id,model,requests,input_tokens,output_tokens) VALUES(?,?,?,?,?,?,?,?)`, timestamp(now), "assistant_review", "g", "a", "jev", 2, 40, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.AddJudgeUsage(ctx, JudgeUsage{At: now, Purpose: "memory", GoalID: "g", TaskID: "a", Model: "jev", Requests: 1}); err != nil {
		t.Fatalf("reopened CHECK rejected memory: %v", err)
	}
	tasks, err := s.JudgeUsageBy(ctx, "g")
	if err != nil || tasks["a"].Requests != 3 {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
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
	rows := []JudgeUsage{
		// Today and this month in UTC, despite the local zone.
		{At: now, Purpose: "relevant_files", GoalID: "g", TaskID: "a", RunID: 7, Model: "jev", Requests: 3, InputTokens: 1000, OutputTokens: 5},
		{At: now.Add(-24 * time.Hour), Purpose: "curator", GoalID: "g", TaskID: "b", Model: "jev", Requests: 1, InputTokens: 200, Error: "judge HTTP 429: busy"},
		{At: now, Purpose: "assistant_review", GoalID: "g", TaskID: "a", RunID: 7, Model: "jev", Requests: 1, InputTokens: 500, OutputTokens: 10},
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

func judgeUsageBeforeReview(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE judge_usage (id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL, purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator','lessons','assistant_detect')), goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL, requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, error TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	at := timestamp(time.Date(2026, 10, 10, 14, 30, 0, 0, time.UTC))
	for _, requests := range []int{2, 9} {
		if _, err := db.Exec(`INSERT INTO judge_usage(at,purpose,goal_id,task_id,model,requests,input_tokens,output_tokens) VALUES(?,?,?,?,?,?,?,?)`, at, "assistant_detect", "g", "a", "jev", requests, 40, 1); err != nil {
			t.Fatal(err)
		}
	}
	// Delete the highest id so retaining rows alone cannot retain the next generated id.
	if _, err := db.Exec(`DELETE FROM judge_usage WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func judgeUsageAssistantReviewExisting(t *testing.T) {
	path := judgeUsageBeforeReview(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	// Local midnight is the preceding UTC day, shared with the retained row.
	now := time.Date(2026, 10, 11, 0, 30, 0, 0, time.FixedZone("KST", 9*3600))
	if err := s.AddJudgeUsage(ctx, JudgeUsage{At: now.Add(-24 * time.Hour), Purpose: "assistant_review", GoalID: "g", TaskID: "a", RunID: 7, Model: "jev", Requests: 1, InputTokens: 5, OutputTokens: 1}); err != nil {
		t.Fatal("reopened CHECK rejected assistant_review:", err)
	}
	if err := s.AddJudgeUsage(ctx, JudgeUsage{At: now, Purpose: "review", GoalID: "g", TaskID: "a", Model: "jev"}); err == nil {
		t.Fatal("reopened CHECK accepted review")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.AddJudgeUsage(ctx, JudgeUsage{At: now, Purpose: "assistant_review", GoalID: "h", TaskID: "b", RunID: 8, Model: "jev", Requests: 4, InputTokens: 9, OutputTokens: 2}); err != nil {
		t.Fatal("second open rejected assistant_review:", err)
	}
	var count int
	var ids string
	if err := s.db.QueryRow(`SELECT COUNT(*),group_concat(id) FROM judge_usage`).Scan(&count, &ids); err != nil || count != 3 || ids != "1,3,4" {
		t.Fatalf("rows = %d %q %v; want retained id 1 and fresh ids 3,4", count, ids, err)
	}
	checkJudgeReviewSums(t, s, now)
}

func checkJudgeReviewSums(t *testing.T, s *Store, now time.Time) {
	ctx := context.Background()
	totals, err := s.JudgeTotals(ctx, now)
	want := JudgeTotals{Today: JudgeTotal{6, 49, 3, 49, 2}, Month: JudgeTotal{7, 54, 4, 54, 3}, All: JudgeTotal{7, 54, 4, 54, 3}}
	if err != nil || totals != want {
		t.Fatalf("totals = %+v, %v; want %+v", totals, err, want)
	}
	goals, err := s.JudgeUsageBy(ctx, "")
	if err != nil || !reflect.DeepEqual(goals, map[string]JudgeTotal{"g": {3, 45, 2, 45, 2}, "h": {4, 9, 2, 9, 1}}) {
		t.Fatalf("goals = %+v, %v", goals, err)
	}
	tasks, err := s.JudgeUsageBy(ctx, "g")
	if err != nil || !reflect.DeepEqual(tasks, map[string]JudgeTotal{"a": {3, 45, 2, 45, 2}}) {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
}

func judgeUsageAssistantReviewInvalidPurpose(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.AddJudgeUsage(context.Background(), JudgeUsage{At: time.Now(), Purpose: "assistant", GoalID: "g", TaskID: "a", Model: "jev"}); err == nil {
		t.Fatal("purpose CHECK accepted assistant")
	}
}
func judgeUsageSourceTotals(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Date(2026, 10, 10, 23, 30, 0, 0, time.FixedZone("KST", 9*3600))
	for _, u := range []JudgeUsage{
		{At: now, GoalID: "g", TaskID: "a", Model: "jev-preview", Requests: 1, InputTokens: 10, OutputTokens: 1},
		{At: now, GoalID: "g", TaskID: "b", Model: "typesafe:jev-latest", Requests: 2, InputTokens: 20, OutputTokens: 2},
		{At: now, GoalID: "h", TaskID: "a", Model: "local:laya", Requests: 3, InputTokens: 30, OutputTokens: 3},
		{At: now.Add(-24 * time.Hour), GoalID: "g", TaskID: "a", Model: "codex:gpt-6-luna", Requests: 4, InputTokens: 40, OutputTokens: 4},
		{At: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC), GoalID: "h", TaskID: "b", Model: "typesafe:jev-preview", Requests: 5, InputTokens: 50, OutputTokens: 5},
		{At: now, GoalID: "g", TaskID: "c", Model: "local:laya", Requests: 1, Error: "judge HTTP 500"},
		{At: now, GoalID: "g", TaskID: "d", Model: "coral:deepseek", Requests: 1, Error: "judge HTTP 401"},
		{At: now, GoalID: "h", TaskID: "c", Model: "typesafe:jev-preview", Requests: 1, Error: "judge HTTP 500"},
	} {
		u.Purpose = "lessons"
		if err := s.AddJudgeUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	totals, err := s.JudgeTotals(ctx, now)
	want := JudgeTotals{Today: JudgeTotal{9, 60, 6, 30, 3}, Month: JudgeTotal{13, 100, 10, 30, 3}, All: JudgeTotal{18, 150, 15, 80, 4}}
	if err != nil || totals != want {
		t.Fatalf("totals = %+v, %v; want %+v", totals, err, want)
	}
	for _, tc := range []struct {
		goal string
		want map[string]JudgeTotal
	}{
		{"", map[string]JudgeTotal{"g": {9, 70, 7, 30, 2}, "h": {9, 80, 8, 50, 2}}},
		{"g", map[string]JudgeTotal{"a": {5, 50, 5, 10, 1}, "b": {2, 20, 2, 20, 1}, "c": {1, 0, 0, 0, 0}, "d": {1, 0, 0, 0, 0}}},
		{"h", map[string]JudgeTotal{"a": {3, 30, 3, 0, 0}, "b": {5, 50, 5, 50, 1}, "c": {1, 0, 0, 0, 1}}},
	} {
		got, err := s.JudgeUsageBy(ctx, tc.goal)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("goal %q totals = %+v, %v; want %+v", tc.goal, got, err, tc.want)
		}
	}
}

func checkJudgeSums(t *testing.T, s *Store, now time.Time) {
	ctx := context.Background()
	totals, err := s.JudgeTotals(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := JudgeTotals{Today: JudgeTotal{4, 1500, 15, 1500, 2}, Month: JudgeTotal{5, 1700, 15, 1700, 3}, All: JudgeTotal{7, 1730, 16, 1730, 4}}
	if totals != want {
		t.Fatalf("totals = %+v; want %+v", totals, want)
	}
	goals, err := s.JudgeUsageBy(ctx, "")
	if err != nil || !reflect.DeepEqual(goals, map[string]JudgeTotal{"g": {5, 1700, 15, 1700, 3}, "h": {2, 30, 1, 30, 1}}) {
		t.Fatalf("goals = %+v, %v", goals, err)
	}
	tasks, err := s.JudgeUsageBy(ctx, "g")
	if err != nil || !reflect.DeepEqual(tasks, map[string]JudgeTotal{"a": {4, 1500, 15, 1500, 2}, "b": {1, 200, 0, 200, 1}}) {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	empty, err := s.JudgeTotals(ctx, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || empty.Today != (JudgeTotal{}) || empty.Month != (JudgeTotal{}) || empty.All != want.All {
		t.Fatalf("next year totals = %+v, %v", empty, err)
	}
}
