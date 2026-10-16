package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func compareDB(t *testing.T, dir string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func compareSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func compareAt(minutes int) time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

func consoleCompareFixture(t *testing.T, id string, sources ...string) (string, *store.Store, *sql.DB) {
	dir, s, cfg := compareFixture(t)
	data := comparePlanJSON(id, "a", "b")
	if len(sources) > 0 {
		var plan comparePlan
		if err := json.Unmarshal(data, &plan); err != nil {
			t.Fatal(err)
		}
		plan.Tasks = sources
		var err error
		data, err = json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
	}
	if code, err := compareRegister(context.Background(), s, data, cfg, io.Discard); code != 0 || err != nil {
		t.Fatalf("register: %d %v", code, err)
	}
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id=?", compareAt(0).Format(time.RFC3339), "theora-compare-"+id)
	compareSQL(t, db, "UPDATE tasks SET status='pending',attempt=0 WHERE goal_id=?", "theora-compare-"+id)
	return dir, s, db
}

func compareTaskState(t *testing.T, db *sql.DB, id, task, status string, attempt int) {
	compareSQL(t, db, "UPDATE tasks SET status=?,attempt=? WHERE goal_id=? AND id=?", status, attempt, "theora-compare-"+id, task)
}

func compareReportRun(t *testing.T, s *store.Store, id, task string, r store.Run, minute int) int64 {
	ctx := context.Background()
	r.GoalID, r.TaskID, r.StartedAt = "theora-compare-"+id, task, compareAt(minute)
	input := r
	input.Status, input.Failure, input.Result, input.Usage = "", "", "", store.Usage{}
	run, err := s.StartRun(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status == "running" {
		return run
	}
	status := r.Status
	if status == "" {
		status = "succeeded"
	}
	if err := s.FinishRun(ctx, run, status, r.Failure, r.Result, r.Usage, compareAt(minute+1)); err != nil {
		t.Fatal(err)
	}
	return run
}

func comparePass(t *testing.T, s *store.Store, db *sql.DB, id, task string, attempt, round, minute int) {
	compareTaskState(t, db, id, task, "done", attempt)
	compareReportRun(t, s, id, task, store.Run{Attempt: attempt, Stage: "prepare"}, minute)
	for r := 1; r <= round; r++ {
		compareReportRun(t, s, id, task, store.Run{Attempt: attempt, Round: r, Stage: "implement", Usage: store.Usage{Input: 100, CachedInput: 20, Output: 10}}, minute+r*2-1)
		review := store.Run{Attempt: attempt, Round: r, Stage: "review", Result: `{"verdict":"pass"}`}
		if r != round {
			review.Status, review.Failure, review.Result = "failed", graph.ReviewRejected, `{"findings":[{},{}]}`
		}
		compareReportRun(t, s, id, task, review, minute+r*2)
	}
}

type compareTestCell struct {
	Task, Status, Outcome                           string
	Attempt, Execution, Rounds, Questions, Findings int
	Finished                                        bool
	ImplementUncached                               int64   `json:"implement_uncached"`
	ImplementOutput                                 int64   `json:"implement_output"`
	WallMin                                         float64 `json:"wall_min"`
}

type compareTestReport struct {
	ID, Goal   string
	Tasks      map[string]int
	Summary    []compareSummary
	Arms       []consoleRow
	PairsTotal int `json:"pairs_total"`
	Pairs      []struct {
		Pair        int
		Source      string
		SourceTitle string         `json:"source_title"`
		SourceSeq   map[string]int `json:"source_seq"`
		Arms        map[string]compareTestCell
	}
	Rule *struct {
		Pairs               int
		PassGapPoints       map[string]float64  `json:"pass_gap_points"`
		ImplementTokenRatio map[string]*float64 `json:"implement_token_ratio"`
	}
}

func compareReadReport(t *testing.T, s *store.Store, dir, id string) compareTestReport {
	var report compareTestReport
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/compare/report/"+id)), &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func TestConsoleCompareList(t *testing.T) {
	dir, s, db := consoleCompareFixture(t, "a-old")
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	if code, err := compareRegister(context.Background(), s, comparePlanJSON("z-new", "a", "b"), cfg, io.Discard); code != 0 || err != nil {
		t.Fatalf("register: %d %v", code, err)
	}
	compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id='theora-compare-z-new'", compareAt(1).Format(time.RFC3339))
	compareSQL(t, db, "UPDATE tasks SET status='pending' WHERE goal_id='theora-compare-z-new'")
	comparePass(t, s, db, "a-old", "p1-a", 1, 1, 10)
	comparePass(t, s, db, "z-new", "p1-b", 1, 1, 10)
	compareTaskState(t, db, "a-old", "p2-b", "running", 1)
	var list struct {
		Compares []struct {
			ID      string
			Arms    []struct{ Name, Provider, Model string }
			Pairs   int
			Tasks   map[string]int
			Summary []compareSummary
		}
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/compare")), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Compares) != 2 || list.Compares[0].ID != "z-new" || list.Compares[1].ID != "a-old" {
		t.Fatalf("list: %+v", list)
	}
	for _, row := range list.Compares {
		compareEqual(t, []any{row.Pairs, len(row.Arms)}, []any{2, 2})
		compareEqual(t, []any{row.Arms[0].Name, row.Arms[0].Provider, row.Arms[0].Model, row.Arms[1].Model}, []any{"a", "codex", "first", "other"})
		want := map[string]int{"total": 4, "done": 1, "running": 0, "blocked": 0, "pending": 3}
		arm := 1
		if row.ID == "a-old" {
			want["running"], want["pending"], arm = 1, 2, 0
		}
		compareEqual(t, row.Tasks, want)
		compareEqual(t, []int{row.Summary[arm].N, row.Summary[arm].Passed, row.Summary[1-arm].N}, []int{1, 1, 0})
	}
}

func TestConsoleCompareReport(t *testing.T) {
	dir, s, db := consoleCompareFixture(t, "report")
	comparePass(t, s, db, "report", "p1-a", 1, 1, 10)
	comparePass(t, s, db, "report", "p1-b", 1, 2, 20)
	compareReportRun(t, s, "report", "p2-a", store.Run{Stage: "prepare", Attempt: 1}, 30)
	compareReportRun(t, s, "report", "p2-a", store.Run{Stage: "implement", Attempt: 1, Round: 1, Status: "failed", Failure: graph.GateFailed, Usage: store.Usage{Input: 100, CachedInput: 20, Output: 10}}, 31)
	comparePass(t, s, db, "report", "p2-a", 2, 2, 40)
	compareTaskState(t, db, "report", "p2-b", "running", 1)
	compareReportRun(t, s, "report", "p2-b", store.Run{Stage: "prepare", Attempt: 1}, 50)
	compareReportRun(t, s, "report", "p2-b", store.Run{Stage: "implement", Attempt: 1, Round: 1}, 51)
	compareReportRun(t, s, "report", "p2-b", store.Run{Stage: "review", Attempt: 1, Round: 1, Status: "failed", Failure: graph.ReviewRejected}, 52)
	compareReportRun(t, s, "report", "p2-b", store.Run{Stage: "implement", Attempt: 1, Round: 2, Status: "running"}, 53)
	report := compareReadReport(t, s, dir, "report")
	checkCompareSummary(t, report)
	p1, p2 := report.Pairs[0], report.Pairs[1]
	compareEqual(t, p1.Arms["a"], compareTestCell{Task: "p1-a", Status: "done", Attempt: 1, Execution: 1, Finished: true, Outcome: "passed", Rounds: 1, ImplementUncached: 80, ImplementOutput: 10, WallMin: 3})
	compareEqual(t, p1.Arms["b"], compareTestCell{Task: "p1-b", Status: "done", Attempt: 1, Execution: 1, Finished: true, Outcome: "passed", Rounds: 2, ImplementUncached: 160, ImplementOutput: 20, WallMin: 5, Findings: 2})
	compareEqual(t, []any{p2.Arms["a"].Attempt, p2.Arms["a"].Outcome, p2.Arms["b"].Status, p2.Arms["b"].Finished, p2.Arms["b"].Outcome}, []any{2, "passed", "running", false, ""})
	source, err := s.Task(context.Background(), graph.TaskRef{GoalID: "source", ID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Goal(context.Background(), "source")
	if err != nil {
		t.Fatal(err)
	}
	if p1.SourceTitle != source.Title || p1.SourceSeq["goal"] != goal.Seq || p1.SourceSeq["task"] != source.Seq {
		t.Fatalf("source: %+v", p1)
	}
	if report.Rule == nil || report.Rule.PassGapPoints["b"] != 33.3 || *report.Rule.ImplementTokenRatio["b"] != 0.5 {
		t.Fatalf("rule: %+v", report.Rule)
	}
	t.Run("pending and one arm", testComparePending)
	t.Run("r1 metric", testCompareR1)
	t.Run("continuations", testCompareContinuations)
	t.Run("retry resets attempt number", testCompareAttemptReset)
	for _, id := range []string{"add", "tasks"} {
		dir, s, _ := consoleCompareFixture(t, id)
		if report := compareReadReport(t, s, dir, id); report.ID != id {
			t.Fatal(report)
		}
	}
	req := httptest.NewRequest("GET", "http://localhost:1234/api/compare/report/missing", nil)
	out := httptest.NewRecorder()
	uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, req)
	if out.Code != 404 {
		t.Fatalf("missing: %d %s", out.Code, out.Body)
	}
}

func compareEqual(t *testing.T, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v; want %+v", got, want)
	}
}

func checkCompareSummary(t *testing.T, report compareTestReport) {
	compareEqual(t, []int{len(report.Summary), len(report.Pairs), report.PairsTotal}, []int{2, 2, 2})
	a, b := report.Summary[0], report.Summary[1]
	compareEqual(t, []any{a.N, a.Passed, a.R1Passed, *a.PassRate, *a.R1PassRate, *a.RoundsMean, a.ImplementUncached, a.ImplementOutput, *a.WallMeanMin, a.Findings}, []any{3, 2, 1, 0.667, 0.333, 1.3, 320, 40, 3.3, 2})
	compareEqual(t, []any{b.N, b.Passed, b.R1Passed, *b.PassRate, *b.R1PassRate, *b.RoundsMean, b.ImplementUncached, b.ImplementOutput, *b.WallMeanMin, b.Findings}, []any{1, 1, 0, 1.0, 0.0, 2.0, 160, 20, 5.0, 2})
}

func testComparePending(t *testing.T) {
	dir, s, db := consoleCompareFixture(t, "pending", "source/one", "source/two", "source/one")
	report := compareReadReport(t, s, dir, "pending")
	if report.Tasks["pending"] != 6 || report.Tasks["total"] != 6 || report.Rule != nil {
		t.Fatalf("pending: %+v", report)
	}
	for _, summary := range report.Summary {
		compareEqual(t, summary, compareSummary{Arm: summary.Arm})
	}
	for _, pair := range report.Pairs {
		for _, cell := range pair.Arms {
			if cell.Status != "pending" || cell.Finished {
				t.Fatalf("pending cell: %+v", cell)
			}
		}
	}
	comparePass(t, s, db, "pending", "p1-a", 1, 1, 10)
	report = compareReadReport(t, s, dir, "pending")
	if report.Summary[0].N != 1 || report.Summary[1].N != 0 || report.Rule != nil {
		t.Fatalf("one arm: %+v", report)
	}
}

func testCompareR1(t *testing.T) {
	dir, s, db := consoleCompareFixture(t, "r1")
	for attempt := 1; attempt <= 20; attempt++ {
		comparePass(t, s, db, "r1", "p1-a", attempt, 1, attempt*10)
		comparePass(t, s, db, "r1", "p1-b", attempt, 2, attempt*10+3)
	}
	report := compareReadReport(t, s, dir, "r1")
	compareEqual(t, []int{report.Summary[0].N, report.Summary[0].R1Passed, report.Summary[1].N, report.Summary[1].R1Passed}, []int{20, 20, 20, 0})
	if *report.Summary[0].PassRate != *report.Summary[1].PassRate || report.Rule.PassGapPoints["b"] != 100 {
		t.Fatalf("r1: %+v", report)
	}
	// No implement tokens in a finished prepare failure: the ratio denominator is zero.
	dir, s, db = consoleCompareFixture(t, "zero")
	for _, task := range []string{"p1-a", "p1-b"} {
		compareTaskState(t, db, "zero", task, "blocked", 1)
		compareReportRun(t, s, "zero", task, store.Run{Stage: "prepare", Attempt: 1, Status: "failed", Failure: graph.InternalError}, 10)
	}
	report = compareReadReport(t, s, dir, "zero")
	if report.Rule == nil || report.Rule.ImplementTokenRatio["b"] != nil {
		t.Fatalf("zero ratio: %+v", report)
	}
}

func testCompareContinuations(t *testing.T) {
	for _, failure := range []graph.Failure{graph.NeedsInput, graph.GateFailed, graph.InternalError} {
		t.Run(string(failure), func(t *testing.T) {
			dir, s, db := consoleCompareFixture(t, "flow")
			task := "p1-b"
			compareTaskState(t, db, "flow", task, "blocked", 1)
			stage := "implement"
			if failure == graph.InternalError {
				stage = "prepare"
			}
			first := compareReportRun(t, s, "flow", task, store.Run{Stage: stage, Attempt: 1, Round: 1, Status: "failed", Failure: failure, Usage: store.Usage{Input: 12}}, 10)
			report := compareReadReport(t, s, dir, "flow")
			if report.Summary[1].N != 1 || report.Pairs[0].Arms["b"].Outcome != string(failure) {
				t.Fatalf("blocked: %+v", report)
			}
			compareTaskState(t, db, "flow", task, "running", 1)
			if failure != graph.NeedsInput {
				compareReportRun(t, s, "flow", task, store.Run{Stage: "prepare", Attempt: 1}, 12)
			}
			run := compareReportRun(t, s, "flow", task, store.Run{Stage: "implement", Attempt: 1, Round: 1, Status: "running"}, 13)
			if failure == graph.NeedsInput {
				if err := s.AppendEvent(context.Background(), run, "note", fmt.Sprintf(`{"continued_from":%d}`, first), compareAt(13)); err != nil {
					t.Fatal(err)
				}
			}
			report = compareReadReport(t, s, dir, "flow")
			want, execution, questions := 1, 2, 0
			if failure == graph.NeedsInput {
				want, execution, questions = 0, 1, 1
			}
			cell := report.Pairs[0].Arms["b"]
			compareEqual(t, []any{report.Summary[1].N, cell.Status, cell.Finished, cell.Execution, cell.Questions}, []any{want, "running", false, execution, questions})
			if err := s.FinishRun(context.Background(), run, "succeeded", "", "", store.Usage{Input: 20, Output: 2}, compareAt(14)); err != nil {
				t.Fatal(err)
			}
			compareReportRun(t, s, "flow", task, store.Run{Stage: "review", Attempt: 1, Round: 1, Result: `{"verdict":"pass"}`}, 14)
			compareTaskState(t, db, "flow", task, "done", 1)
			report = compareReadReport(t, s, dir, "flow")
			cell = report.Pairs[0].Arms["b"]
			compareEqual(t, []any{report.Summary[1].N, report.Summary[1].Passed, cell.Outcome, cell.Execution, cell.Questions}, []any{want + 1, 1, "passed", execution, questions})
		})
	}
}

func testCompareAttemptReset(t *testing.T) {
	dir, s, db := consoleCompareFixture(t, "reset")
	for attempt := 1; attempt <= 2; attempt++ {
		compareReportRun(t, s, "reset", "p1-a", store.Run{Stage: "prepare", Attempt: attempt}, attempt*10)
		compareReportRun(t, s, "reset", "p1-a", store.Run{Stage: "implement", Attempt: attempt, Round: 1, Status: "failed", Failure: graph.GateFailed}, attempt*10+1)
	}
	compareTaskState(t, db, "reset", "p1-a", "running", 1)
	compareReportRun(t, s, "reset", "p1-a", store.Run{Stage: "prepare", Attempt: 1}, 30)
	run := compareReportRun(t, s, "reset", "p1-a", store.Run{Stage: "implement", Attempt: 1, Round: 1, Status: "running"}, 31)
	report := compareReadReport(t, s, dir, "reset")
	cell := report.Pairs[0].Arms["a"]
	compareEqual(t, []any{report.Summary[0].N, cell.Attempt, cell.Execution, cell.Status, cell.Finished}, []any{2, 1, 2, "running", false})
	if err := s.FinishRun(context.Background(), run, "succeeded", "", "", store.Usage{}, compareAt(32)); err != nil {
		t.Fatal(err)
	}
	compareReportRun(t, s, "reset", "p1-a", store.Run{Stage: "review", Attempt: 1, Round: 1}, 32)
	compareTaskState(t, db, "reset", "p1-a", "done", 1)
	report = compareReadReport(t, s, dir, "reset")
	cell = report.Pairs[0].Arms["a"]
	compareEqual(t, []any{report.Summary[0].N, cell.Attempt, cell.Execution, cell.Outcome, cell.Finished}, []any{3, 1, 2, "passed", true})
}

func TestConsoleCompareTasks(t *testing.T) {
	dir, s, cfg := compareFixture(t)
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE tasks SET status='done' WHERE goal_id='source'")
	for _, id := range []string{"theora-excluded", "ordinary"} {
		tasks := []graph.Task{{GoalID: id, ID: "work", Title: "needle", Spec: "spec", Status: graph.Pending, Touches: []string{"a"}}}
		if id == "ordinary" {
			tasks[0].Compare = `{"source":"source/one","arm":"a"}`
		}
		if err := s.AddGoal(context.Background(), graph.Goal{ID: id, Title: id, Spec: "spec"}, tasks, nil); err != nil {
			t.Fatal(err)
		}
		compareCandidateRuns(t, s, id, "work")
	}
	compareCandidateRuns(t, s, "source", "goal-review")
	if code, err := compareRegister(context.Background(), s, comparePlanJSON("exclude", "a", "b"), cfg, io.Discard); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	compareSQL(t, db, "UPDATE tasks SET status='done'")
	var result struct {
		Rows []struct {
			Goal, ID, Title string
			Touches         int
			MergedAt        time.Time `json:"merged_at"`
		}
		Total, Page int
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/compare/candidates")), &result); err != nil {
		t.Fatal(err)
	}
	compareEqual(t, []int{result.Total, len(result.Rows), result.Page}, []int{2, 2, 1})
	for _, row := range result.Rows {
		compareEqual(t, []any{row.Goal, row.ID == "unmerged", row.Touches == 0, row.MergedAt.IsZero()}, []any{"source", false, false, false})
		if _, _, err := compareSource(context.Background(), s, row.Goal+"/"+row.ID); err != nil {
			t.Fatal(err)
		}
	}
	selected := map[string]bool{}
	for _, row := range result.Rows {
		selected[row.Goal+"/"+row.ID] = true
	}
	checkCompareCandidateValidation(t, s, selected)
	compareSQL(t, db, "UPDATE tasks SET status='running' WHERE goal_id='source' AND id='one'")
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/compare/candidates")), &result); err != nil {
		t.Fatal(err)
	}
	compareEqual(t, result.Total, 1)
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/compare/candidates?q=둘")), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.Rows[0].ID != "two" {
		t.Fatalf("search: %+v", result)
	}
	testCompareCandidatePages(t)
}

func compareCandidateRuns(t *testing.T, s *store.Store, goal, task string) {
	for _, stage := range []string{"implement", "merge"} {
		id, err := s.StartRun(context.Background(), store.Run{GoalID: goal, TaskID: task, Stage: stage, Attempt: 1, Round: 1, BaseCommit: "base", StartedAt: compareAt(10)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(context.Background(), id, "succeeded", "", "", store.Usage{}, compareAt(11)); err != nil {
			t.Fatal(err)
		}
	}
}

func checkCompareCandidateValidation(t *testing.T, s *store.Store, selected map[string]bool) {
	goals, err := s.Goals(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, goal := range goals {
		tasks, err := s.Tasks(context.Background(), goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			name := goal.ID + "/" + task.ID
			_, _, err := compareSource(context.Background(), s, name)
			compareEqual(t, selected[name], err == nil && task.Status == graph.Done)
		}
	}
}

func testCompareCandidatePages(t *testing.T) {
	dir, s := projectStore(t)
	tasks := []graph.Task{}
	for i := 0; i < 51; i++ {
		tasks = append(tasks, graph.Task{GoalID: "pages", ID: fmt.Sprintf("t%d", i), Title: "searchable", Spec: "spec", Status: graph.Pending, Touches: []string{"core"}})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "pages", Title: "pages", Spec: "spec"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE tasks SET status='done' WHERE goal_id='pages'")
	for i, task := range tasks {
		for _, stage := range []string{"implement", "merge"} {
			id, err := s.StartRun(context.Background(), store.Run{GoalID: task.GoalID, TaskID: task.ID, Stage: stage, Attempt: 1, Round: 1, BaseCommit: "base", StartedAt: compareAt(i)})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.FinishRun(context.Background(), id, "succeeded", "", "", store.Usage{}, compareAt(i+1)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, page := range []string{"1", "2", "3"} {
		var candidates, done struct {
			Rows        []struct{ Goal, ID string }
			Total, Page int
		}
		for path, target := range map[string]any{"/api/compare/candidates": &candidates, "/api/done": &done} {
			if err := json.Unmarshal([]byte(consoleGet(t, s, dir, path+"?q=SEARCHABLE&page="+page)), target); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(candidates, done) || candidates.Total != 51 {
			t.Fatalf("pagination: %+v %+v", candidates, done)
		}
	}
	for _, page := range []string{"0", "bad"} {
		r := httptest.NewRequest("GET", "/api/compare/candidates?page="+page, nil)
		_, err, code := consoleAPI(r, s, dir)
		if code != 400 || err == nil {
			t.Fatalf("page %s: %d %v", page, code, err)
		}
	}
}

func compareWriteFixture(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s, cfg := compareFixture(t)
	if err := config.Save(filepath.Join(dir, ".theora", "config", "theora.json"), cfg); err != nil {
		t.Fatal(err)
	}
	c := newConsoleControl(context.Background(), dir, "127.0.0.1:1", newConsoleSignals())
	c.models = func(ctx context.Context, project, provider string) (consoleModelList, error) {
		windows, _ := compareCatalog(config.Role{})
		return consoleModelList{Catalog: windows}, nil
	}
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", c.wake, c.signals, c)
}

func TestConsoleCompareAdd(t *testing.T) {
	dir, s, c, h := compareWriteFixture(t)
	// Successful registration must connect to the supplied wake address.
	address, accepted := quotaListener(t)
	c.wake = address
	data := comparePlanJSON("add", "a", "b")
	out := consolePost(h, "/compare/add", string(data))
	if out.Code != 200 {
		t.Fatalf("POST: %d %s", out.Code, out.Body)
	}
	awaitSignal(t, accepted)
	var response struct {
		Goal         string
		Pairs, Tasks int
	}
	if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Goal != "theora-compare-add" || response.Pairs != 2 || response.Tasks != 4 {
		t.Fatal(response)
	}
	_, cli, cfg := compareFixture(t)
	checkCompareHTTPGoal(t, s, cli, cfg, data, response.Goal)
	if text := consoleGet(t, s, dir, "/compare/report/add"); text != consoleIndex(t) {
		t.Fatal("report path is not the shell")
	}
	if out := consolePost(h, "/compare/add", string(data)); out.Code != 409 {
		t.Fatalf("duplicate: %d %s", out.Code, out.Body)
	}
	testCompareAddErrors(t, s, c, h, cfg)
	testCompareAddRace(t)
	t.Run("paths", checkComparePaths)
}

func checkCompareHTTPGoal(t *testing.T, s, cli *store.Store, cfg config.Config, data []byte, id string) {
	if code, err := compareRegister(context.Background(), cli, data, cfg, io.Discard); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	httpGoal, err := s.Goal(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	cliGoal, err := cli.Goal(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	httpTasks, err := s.Tasks(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	cliTasks, err := cli.Tasks(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, httpGoal, cliGoal)
	compareEqual(t, httpTasks, cliTasks)
}

func checkComparePaths(t *testing.T) {
	for _, path := range []string{"/compare", "/compare/report/add", "/compare/report/tasks", "/api/compare", "/api/compare/candidates", "/api/compare/report/add", "/compare/add"} {
		if !uiKnownPath(path) {
			t.Fatalf("unknown %s", path)
		}
	}
	if !consoleWritePath("/compare/add") || !consolePage("/compare/report/add") || !consoleResourcePath("/api/compare/report/tasks") || consolePage("/compare/add") || consoleResourcePath("/api/compare/report/add/extra") {
		t.Fatal("path classification")
	}
}

func testCompareAddErrors(t *testing.T, s *store.Store, c *consoleControl, h http.Handler, cfg config.Config) {
	invalid := []byte(`{"id":"bad","arms":{},"tasks":[]}`)
	_, cliErr := compareRegister(context.Background(), s, invalid, cfg, io.Discard)
	out := consolePost(h, "/compare/add", string(invalid))
	var body map[string]string
	if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if out.Code != 400 || body["error"] != cliErr.Error() {
		t.Fatalf("validation: %d %s / %v", out.Code, out.Body, cliErr)
	}
	valid := string(comparePlanJSON("other", "a", "b"))
	for _, body := range []string{strings.Replace(valid, `"id":`, `"unknown":1,"id":`, 1), valid + ` {}`, `[]`} {
		if out := consolePost(h, "/compare/add", body); out.Code != 400 {
			t.Fatalf("strict JSON: %d %s", out.Code, out.Body)
		}
	}
	for _, tc := range []struct {
		media, site string
		code        int
	}{{"text/plain", "", 400}, {"application/json", "cross-site", 403}} {
		req := httptest.NewRequest("POST", "http://localhost:1234/compare/add", strings.NewReader(valid))
		req.Header.Set("Content-Type", tc.media)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != tc.code {
			t.Fatalf("headers: %d %s", out.Code, out.Body)
		}
	}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, errors.New("catalog failed")
	}
	if out := consolePost(h, "/compare/add", valid); out.Code != 502 || !strings.Contains(out.Body.String(), "catalog failed") {
		t.Fatalf("catalog: %d %s", out.Code, out.Body)
	}
}

func testCompareAddRace(t *testing.T) {
	_, s, c, h := compareWriteFixture(t)
	inserted := false
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		if !inserted {
			inserted = true
			if err := s.AddGoal(context.Background(), graph.Goal{ID: "theora-compare-race", Title: "race", Spec: "spec"}, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		windows, _ := compareCatalog(config.Role{})
		return consoleModelList{Catalog: windows}, nil
	}
	out := consolePost(h, "/compare/add", string(comparePlanJSON("race", "a", "b")))
	if !inserted || out.Code != 409 {
		t.Fatalf("PK race: %d %s", out.Code, out.Body)
	}
}

func TestConsoleCompareShell(t *testing.T) {
	html := mustConsoleAsset(t, "index.html")
	views := mustConsoleAsset(t, "views.js")
	js := mustConsoleAsset(t, "console.js")
	requireConsoleText(t, html, `title="비교" href="/compare"`, `data-icon="compare"`)
	requireConsoleText(t, views, "compare: icon(", "export function compareList(", "export function compareReport(", "export function compareDialog(")
	requireConsoleText(t, js, "compare:'비교'", "screen==='compare'", "await drawCompare(serial)")
	path := consoleTextSection(t, js, "function consolePath(", "function taskRunLink(")
	requireConsoleText(t, path, "'/compare'", `^\/compare\/report\/[a-z0-9-]{1,24}$`)
	route := consoleTextSection(t, js, "function applyRoute(", "async function leaveSettings(")
	requireConsoleText(t, route, "route==='/compare'", `^\/compare\/report\/[a-z0-9-]{1,24}$`, "?'compare':")
}

func TestConsoleCompareViews(t *testing.T) {
	views := mustConsoleAsset(t, "views.js")
	list := consoleTextSection(t, views, "export function compareList(", "export function compareReport(")
	requireConsoleText(t, list, "actionButton('비교 만들기','compare-new'", `class="btn-accent"`, "비교가 없습니다", "c.pairs", "compareProgress(c.tasks)", "s.passed", "s.n", `data-compare="${esc(c.id)}"`)
	report := consoleTextSection(t, views, "export function compareReport(", "function compareCell(")
	for _, header := range []string{"arm", "시도", "passed", "r1 PASS", "라운드 평균", "impl uncached", "impl output", "wall 평균", "findings"} {
		requireConsoleText(t, report, "'"+header+"'")
	}
	requireConsoleText(t, report, "data.summary.map", "s.n?", "s.r1_pass_rate*100", "s.rounds_mean", "s.implement_uncached", "s.implement_output", "s.wall_mean_min==null", "s.findings")
	requireConsoleText(t, report, `data-task="${esc(p.source)}"`, `data-compare="${esc(data.id)}"`, "p.source_seq.goal", "p.source_seq.task", "p.source_title", "compareCell(data.goal,p.arms[a.name])")
	requireConsoleText(t, report, "/api/compare/report/", `target="_blank"`, "data.created_at", "goalLabel({seq:data.goal_seq", "goalPending?.goal===data.goal", "disabled aria-busy", "'goal-'+(start?'start':'stop')")
	requireConsoleText(t, report, "20쌍 이상", "15%p 이내", "비용 절반 이하", "data.rule?", "data.arms.slice(1)", "pass_gap_points[a.name]", "implement_token_ratio[a.name]", "아직 끝난 attempt가 없는 arm")
	cell := consoleTextSection(t, views, "function compareCell(", "export function compareDialog(")
	requireConsoleText(t, cell, "c.finished?", "badge(c.outcome)", "badge(c.status)", "c.rounds", "c.implement_uncached/1000", "c.implement_output/1000", "c.wall_min", "c.attempt>1||c.execution>1||!c.finished", "c.questions>0", `data-task="${esc(goal+'/'+c.task)}"`)
	requireConsoleText(t, views, "value==null?'–'")
}

func TestConsoleCompareDialogWiring(t *testing.T) {
	js := mustConsoleAsset(t, "console.js")
	views := mustConsoleAsset(t, "views.js")
	dialog := consoleTextSection(t, js, "async function compareDialog(", "async function loadCompareCandidates(")
	requireConsoleText(t, dialog, "ids.has(prefix+n)", "new Set()", "['a','b']", "V.compareArm(name)", "V.compareDialog(prefix+n)", "dialog.showModal()", "get('/api/settings/models')", "form.models=await state.compareModels", "V.modelMenu('compare',arm.dataset.model,form.models)")
	requireConsoleText(t, dialog, "form.page=1;loadCompareCandidates(form)", "form.selected.add(key)", "form.selected.delete(key)", "form.selected.size", "submitCompare(form)", "dialog.onclose", "form.serial++", "dialog.remove()")
	candidates := consoleTextSection(t, js, "async function loadCompareCandidates(", "function pickCompareModel(")
	requireConsoleText(t, candidates, "/api/compare/candidates?q=${encodeURIComponent(query)}&page=${page}", "serial!==form.serial", "page===1?data.rows:form.rows.concat(data.rows)", "V.compareCandidates(form.rows,form.selected)", "page*50>=data.total", "form.page=Math.max(1,page-1)", "$('compare-error').textContent=error.message")
	arm := consoleTextSection(t, views, "export function compareArm(", "export function compareCandidates(")
	requireConsoleText(t, arm, `pattern="[a-z0-9]{1,12}"`, "modelMenu('compare','',models)", "['low','medium','high']", "e==='high'", "fast-toggle", "compare-arm-delete")
	requireConsoleText(t, views, `pattern="[a-z0-9-]{1,24}"`, "compare-arm-add", "compare-more", "compare-cancel", "data-compare-source", "selected.has(taskKey(t))", "t.goal_seq", "t.touches")
	pick := consoleTextSection(t, js, "function pickCompareModel(", "async function compareAction(")
	requireConsoleText(t, pick, "arm.dataset.model=value", "r.provider!=='codex'", "fast.setAttribute('aria-pressed','false')", "V.modelMenu('compare',value,state.compareForm.models)")
	requireConsoleText(t, js, "if(option.closest('.compare-arm')){pickCompareModel(option);return;}", "if(!button.closest('.compare-arm'))roleChanged", "form.dialog.querySelectorAll('.compare-arm').length>2")
	plan := consoleTextSection(t, js, "function comparePlan(", "async function submitCompare(")
	requireConsoleText(t, plan, "Object.hasOwn(arms,name)", "arm 이름이 중복", "if(!r.model)", "arms[name]=[{...r,effort:", "?'priority':'default'", "tasks:[...form.selected]")
	send := consoleTextSection(t, js, "async function submitCompare(", "function goalDialog(")
	requireConsoleSequence(t, send, "if(form.busy || state.writeBusy)return", "const plan=comparePlan(form)", "if(!plan.tasks.length)", "form.busy=true;state.writeBusy=true;fields.disabled=true;button.disabled=true", "await post('/compare/add',plan)", "form.dialog.close();await navigate('/compare/report/'+plan.id)")
	requireConsoleText(t, send, "$('compare-error').textContent=error.message", "state.writeBusy=false", "fields.disabled=false;button.disabled=false")
}

func TestConsoleCompareRefreshWiring(t *testing.T) {
	js := mustConsoleAsset(t, "console.js")
	draw := consoleTextSection(t, js, "async function drawCompare(", "async function compareDialog(")
	requireConsoleSequence(t, draw, "await get(report?'/api'+path:'/api/compare')", "serial!==state.serial || path!==route", "state.compareData=data;paintCompare()")
	requireConsoleSequence(t, draw, "const wrap=$('content-wrap'), top=wrap.scrollTop", "$('content').innerHTML=report?V.compareReport(state.compareData,state.goalPending):V.compareList(state.compareData)", "$('content').querySelector('[data-action=\"compare-new\"]').remove()", "$('page-tools').hidden=false", "$('page-tools').innerHTML=toolbarAction('비교 만들기','compare-new')", "wrap.scrollTop=top")
	requireConsoleText(t, js, "await view(serial)", "events.addEventListener('changed',refreshSignal)", "events.addEventListener('engine',refreshSignal)", "state.goalPending={goal:button.dataset.goal,action};if(screen==='compare')paintCompare()", "state.goalPending=null;if(screen==='compare')paintCompare()")
	requireConsoleText(t, js, "event.target.closest('tr[data-compare]')", "navigate('/compare/report/'+compare.dataset.compare)", "tr[data-project],[data-quota],tr[data-compare]")
}

func TestCompareExecutionOutput(t *testing.T) {
	rows := []store.AttemptRow{{GoalSeq: 1, TaskSeq: 2, Attempt: 1, Execution: 2, Finished: true, Questions: 1}}
	var text strings.Builder
	if err := retroAttemptsOutput(&text, rows, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "exec") || !strings.Contains(text.String(), "finished") || !strings.Contains(text.String(), "true") {
		t.Fatal(text.String())
	}
	text.Reset()
	if err := retroAttemptsOutput(&text, rows, true); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"execution":2`, `"finished":true`, `"questions":1`} {
		if !strings.Contains(text.String(), field) {
			t.Fatal(text.String())
		}
	}
}
