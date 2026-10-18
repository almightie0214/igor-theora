package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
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

func TestJudgeUsageLessonsPurpose(t *testing.T) {
	t.Parallel()
	for _, old := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh", true: "old CHECK"}[old], func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			ctx := context.Background()
			at := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
			before := JudgeUsage{At: at, Purpose: "relevant_files", GoalID: "g", TaskID: "a", RunID: 7, Model: "jev", Requests: 3, InputTokens: 1000, OutputTokens: 5, Error: "old error"}
			if old {
				seedJudgeUsageCheck(t, path, before)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			row := before
			row.Purpose = "lessons"
			if err := s.AddJudgeUsage(ctx, row); err != nil {
				t.Fatal(err)
			}
			var id int64
			if err := s.db.QueryRow("SELECT id FROM judge_usage WHERE purpose='lessons'").Scan(&id); err != nil || (old && id != 201) {
				t.Fatalf("lessons id=%d err=%v", id, err)
			}
			if old {
				var got JudgeUsage
				var stamp string
				err := s.db.QueryRow("SELECT at,purpose,goal_id,task_id,run_id,model,requests,input_tokens,output_tokens,error FROM judge_usage WHERE id=1").Scan(&stamp, &got.Purpose, &got.GoalID, &got.TaskID, &got.RunID, &got.Model, &got.Requests, &got.InputTokens, &got.OutputTokens, &got.Error)
				got.At, _ = time.Parse(time.RFC3339, stamp)
				if err != nil || got != before {
					t.Fatalf("old row changed: %+v err=%v", got, err)
				}
			}
			if err := s.AddJudgeUsage(ctx, JudgeUsage{At: at, Purpose: "invalid"}); err == nil {
				t.Fatal("rebuilt CHECK accepts an invalid purpose")
			}
			// Opening an already-expanded table must leave it and its rows alone.
			if _, err := s.db.Exec("CREATE TRIGGER keep_judge_usage AFTER INSERT ON judge_usage BEGIN SELECT 1; END"); err != nil {
				t.Fatal(err)
			}
			next, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer next.Close()
			var triggers int
			if err := next.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='keep_judge_usage'").Scan(&triggers); err != nil || triggers != 1 {
				t.Fatalf("already-expanded table was rebuilt: %d %v", triggers, err)
			}
		})
	}
}

func seedJudgeUsageCheck(t *testing.T, path string, before JudgeUsage, lessons ...bool) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	defer s.Close()
	definition := strings.Replace(schema, "'curator','lessons','assistant_detect'", "'curator'", 1)
	if len(lessons) > 0 && lessons[0] {
		definition = strings.Replace(schema, ",'assistant_detect'", "", 1)
	}
	if _, err := db.Exec(definition); err != nil {
		t.Fatal(err)
	}
	if err := s.AddJudgeUsage(context.Background(), before); err != nil {
		t.Fatal(err)
	}
	// A deleted highest id must not be reused after rebuilding.
	if _, err := db.Exec("INSERT INTO judge_usage SELECT 200,at,purpose,goal_id,task_id,run_id,model,requests,input_tokens,output_tokens,error FROM judge_usage; DELETE FROM judge_usage WHERE id=200"); err != nil {
		t.Fatal(err)
	}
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
