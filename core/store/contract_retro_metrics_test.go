package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRetroMissedMetrics(t *testing.T) {
	t.Run("missed pointers", checkRetroMissedPointers)
	t.Run("merged review boundaries", checkRetroMergedReview)
	t.Run("late findings", checkRetroLateFindings)
	t.Run("cause agreement", checkRetroCauseAgreement)
	t.Run("cause totals", checkRetroCauseTotals)
}

func checkRetroMissedPointers(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "done", 1, `[]`)
	retroTaskRow(t, s, "G-1", "T-2", "done", 2, `[]`)
	retroTaskRow(t, s, "G-1", "T-3", "ready", 3, `[]`)
	if _, err := s.db.Exec(`UPDATE tasks SET merged_commit='landed' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET goal_review=1 WHERE goal_id='G-1' AND id='T-3'`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Run{
		{Stage: "review", Attempt: 1},
		{Stage: "merge", Attempt: 1, Result: `{"new":"old"}`},
		{Stage: "prepare", Attempt: 2},
		{Stage: "review", Attempt: 2},
	} {
		r.GoalID, r.TaskID, r.StartedAt = "G-1", "T-1", retroAt(-30)
		retroRunRow(t, s, r)
	}
	passed := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", Attempt: 2, StartedAt: retroAt(-20)})
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", Attempt: 2, Status: "failed", Failure: graph.ReviewRejected, StartedAt: retroAt(-19)})
	retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: passed, Attempt: 2, StartedAt: retroAt(-18)})
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", Attempt: 2, StartedAt: retroAt(-10), Result: `{"new":"landed"}`})
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", Attempt: 3, StartedAt: retroAt(-5)})
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", Attempt: 3, StartedAt: retroAt(-4), Result: `{"new":"other"}`})
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", Attempt: 3, StartedAt: retroAt(-3), Status: "failed", Result: `{"new":"landed"}`})
	for i, row := range []struct {
		title, defect string
		at            int
	}{
		{"fix-first", "G-1/T-1", 0}, {"fix-last", "G-1/T-1", 599},
		{"fix-before", "G-1/T-1", -1}, {"fix-until", "G-1/T-1", 600},
		{"spec-change", "", 10}, {"no-review", "G-1/T-2", 10},
	} {
		seq := i + 2
		id := fmt.Sprintf("G-%d", seq)
		if _, err := s.db.Exec(`INSERT INTO goals(id,seq,title,spec,created_at,defect_of) VALUES(?,?,?,'spec',?,?)`, id, seq, row.title, timestamp(retroAt(row.at)), row.defect); err != nil {
			t.Fatal(err)
		}
	}
	result := fmt.Sprintf(`{"missed":[{"finding":1,"task":"T-1","review_run":%d},{"finding":2,"task":"T-1","review_run":0},{"finding":3,"task":"T-2","review_run":0}]}`, passed)
	for _, end := range []int{-1, 0, 600} {
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-3", Stage: "goal_review", StartedAt: retroAt(-2), FinishedAt: retroAt(end), Status: "failed", Failure: graph.ReviewRejected, Result: result})
	}
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-3", Stage: "goal_review", Result: `{"verdict":"pass"}`})
	m := retroRead(t, s)
	retroValue(t, m, "review_missed@G-1/T-1", 4)
	retroIDs(t, m, "review_missed@G-1/T-1", passed)
	retroValue(t, m, "review_missed@G-1/T-2", 2)
	if runs := m.Values["review_missed@G-1/T-2"].Runs; len(runs) != 0 {
		t.Fatalf("review run 0 included: %v", runs)
	}
}

func checkRetroMergedReview(t *testing.T) {
	for _, tc := range []struct {
		name      string
		runs      []Run
		wantError bool
	}{
		{"prepare boundary", []Run{{Stage: "review"}, {Stage: "prepare"}, {Stage: "merge", Result: `{"new":"landed"}`}}, false},
		{"attempt boundary", []Run{{Stage: "review"}, {Stage: "gate", Attempt: 2}, {Stage: "merge", Result: `{"new":"landed"}`}}, false},
		{"child is not independent", []Run{{Stage: "review", ParentRun: 1}, {Stage: "merge", Result: `{"new":"landed"}`}}, false},
		{"no matching merge", []Run{{Stage: "review"}, {Stage: "merge", Result: `{"new":"other"}`}}, false},
		{"invalid merge JSON", []Run{{Stage: "merge", Result: `{"new":`}}, true},
		{"invalid merge commit type", []Run{{Stage: "merge", Result: `{"new":{}}`}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", "done", 1, `[]`)
			if _, err := s.db.Exec(`UPDATE tasks SET merged_commit='landed' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`INSERT INTO goals(id,seq,title,spec,created_at,defect_of) VALUES('G-2',2,'fix','spec',?,'G-1/T-1')`, timestamp(retroAt(0))); err != nil {
				t.Fatal(err)
			}
			parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1})
			for _, r := range tc.runs {
				r.GoalID, r.TaskID = "G-1", "T-1"
				if r.Attempt == 0 {
					r.Attempt = 1
				}
				if r.ParentRun != 0 {
					r.ParentRun = parent
				}
				retroRunRow(t, s, r)
			}
			m, err := s.RetroMetrics(context.Background(), retroAt(0), retroAt(600), nil)
			if tc.wantError {
				var syntax *json.SyntaxError
				var mismatch *json.UnmarshalTypeError
				if !errors.As(err, &syntax) && !errors.As(err, &mismatch) {
					t.Fatalf("merge JSON error not forwarded: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			retroValue(t, m, "review_missed@G-1/T-1", 1)
			if ids := m.Values["review_missed@G-1/T-1"].Runs; len(ids) != 0 {
				t.Fatalf("review outside merge boundary selected: %v", ids)
			}
		})
	}
}

func checkRetroLateFindings(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "ready", 1, `[]`)
	newFinding := `{"findings":[{"severity":"blocking"}]}`
	var ids []int64
	for _, row := range []struct {
		run   Run
		count bool
	}{
		{Run{Attempt: 1, Round: 1, StartedAt: retroAt(-10), Result: newFinding}, false},
		{Run{Attempt: 1, Round: 2, StartedAt: retroAt(-1), FinishedAt: retroAt(0), Result: `{"findings":[{"severity":"blocking"},{"severity":"blocking","reraises":0},{"severity":"blocking","reraises":1},{"severity":"advisory"},{}]}`}, true},
		{Run{Attempt: 1, Round: 3, StartedAt: retroAt(20), Result: newFinding}, true},
		{Run{Attempt: 1, Round: 4, StartedAt: retroAt(599), FinishedAt: retroAt(600), Result: newFinding}, false},
		{Run{Attempt: 2, Round: 2, StartedAt: retroAt(30), Result: newFinding}, false},
		{Run{Attempt: 2, Round: 4, StartedAt: retroAt(40), Result: newFinding}, false},
		{Run{Attempt: 3, Round: 1, StartedAt: retroAt(-20), Result: newFinding}, false},
		{Run{Attempt: 3, Round: 2, StartedAt: retroAt(-10), Result: newFinding}, false},
	} {
		r := row.run
		r.GoalID, r.TaskID, r.Stage = "G-1", "T-1", "review"
		r.Status, r.Failure = "failed", graph.ReviewRejected
		id := retroRunRow(t, s, r)
		if row.count {
			ids = append(ids, id)
		}
	}
	m := retroRead(t, s)
	retroValue(t, m, "review_late@G-1/T-1", 3)
	retroIDs(t, m, "review_late@G-1/T-1", ids...)
}

func checkRetroCauseAgreement(t *testing.T) {
	causePrior := `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false},{"finding":3,"resolved":true},{"finding":4,"resolved":false}]}`
	reviewPrior := `{"prior":[{"finding":3,"resolved":false},{"finding":2,"resolved":false},{"finding":1,"resolved":true},{"finding":5,"resolved":true}]}`
	for _, tc := range []struct {
		name    string
		at      int
		tail    []Run
		want    float64
		present bool
	}{
		{"number matching and rounding", 10, []Run{{Stage: "review", Result: reviewPrior}}, 0.67, true},
		{"disagreement", 10, []Run{{Stage: "review", Result: `{"prior":[{"finding":2,"resolved":true}]}`}}, 0, true},
		{"no matching number", 10, []Run{{Stage: "review", Result: `{"prior":[{"finding":5,"resolved":true}]}`}}, 0, false},
		{"first independent only", 10, []Run{{Stage: "review"}, {Stage: "review", Result: reviewPrior}}, 0, false},
		{"prepare ends execution", 10, []Run{{Stage: "prepare"}, {Stage: "review", Result: reviewPrior}}, 0, false},
		{"reused attempt and round", 10, []Run{{Stage: "prepare", StartedAt: retroAt(5)}, {Stage: "review", Attempt: 8, Round: 9, Result: reviewPrior}}, 0.67, true},
		{"same timestamp review", 20, []Run{{Stage: "review", Result: reviewPrior}}, 0.67, true},
		{"same timestamp prepare", 20, []Run{{Stage: "prepare"}, {Stage: "review", Result: reviewPrior}}, 0, false},
		{"other task", 10, []Run{{TaskID: "T-2", Stage: "review", Result: reviewPrior}}, 0, false},
		{"before period", -1, []Run{{Stage: "review", Result: reviewPrior}}, 0, false},
		{"until excluded", 600, []Run{{Stage: "review", StartedAt: retroAt(601), Result: reviewPrior}}, 0, false},
		{"since included", 0, []Run{{Stage: "review", Result: reviewPrior}}, 0.67, true},
		{"review beyond period", 599, []Run{{Stage: "review", StartedAt: retroAt(601), Result: reviewPrior}}, 0.67, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", "ready", 1, `[]`)
			retroTaskRow(t, s, "G-1", "T-2", "ready", 2, `[]`)
			parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1})
			cause := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: parent, Attempt: 1, Round: 2, StartedAt: retroAt(tc.at), FinishedAt: retroAt(tc.at + 1), Result: causePrior})
			for i, r := range tc.tail {
				r.GoalID = "G-1"
				if r.TaskID == "" {
					r.TaskID = "T-1"
				}
				if r.StartedAt.IsZero() {
					r.StartedAt = retroAt(20 + i)
				}
				retroRunRow(t, s, r)
			}
			m := retroRead(t, s)
			if _, ok := m.Values["cause_agreement"]; ok != tc.present {
				t.Fatalf("cause_agreement presence = %v; want %v", ok, tc.present)
			}
			if tc.present {
				retroValue(t, m, "cause_agreement", tc.want)
				retroIDs(t, m, "cause_agreement", cause)
			}
		})
	}
}

func checkRetroCauseTotals(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "ready", 1, `[]`)
	parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement"})
	first := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: parent, StartedAt: retroAt(10), Result: `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false}]}`})
	second := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: parent, StartedAt: retroAt(11), Result: `{"prior":[{"finding":3,"resolved":false}]}`})
	result := `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false},{"finding":3,"resolved":true}]}`
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", StartedAt: retroAt(5), Result: result})
	independent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", StartedAt: retroAt(20), Result: result})
	retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: independent, StartedAt: retroAt(25), Result: result})
	retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", StartedAt: retroAt(30), Result: result})
	m := retroRead(t, s)
	retroValue(t, m, "cause_agreement", 0.67)
	retroIDs(t, m, "cause_agreement", first, second)
}

func TestRetroMetrics(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RetroTaskMetrics", checkRetroTaskMetrics},
		{"GateFailureItems", checkRetroGateFailureItems},
		{"AcceptedHumanQuestions", checkRetroQuestions},
		{"AttemptLedgerSplitsExecutions", checkAttemptLedgerSplitsExecutions},
		{"AttemptLedgerCompareRows", checkAttemptLedgerCompareRows},
		{"AttemptLedgerLaneTokens", checkAttemptLedgerLaneTokens},
		{"GradeMeasurements", checkGradeMeasurements},
		{"PendingGrades", checkPendingGrades},
		{"CauseLedger", checkCauseLedger},
		{"GradeSchema", checkGradeSchema},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRetroGateFailureItems(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	tasks := []struct{ goal, task string }{
		{"G-1", "T-1"}, {"G-2", "T-2"}, {"G-3", "T-3"}, {"G-4", "T-4"},
	}
	for i, row := range tasks {
		retroTaskRow(t, s, row.goal, row.task, "ready", i+1, `[]`)
	}
	const leaf = `{"failure_items":[{"kind":"go_test","test_key":"leaf","package":"example.org/one","test":"TestParent/child"}]}`
	const junitA = `{"failure_items":[{"kind":"junit","test_key":"ju1","file":"web/src/board.test.tsx","test":"renders board"},{"kind":"junit","test_key":"ju-outside","test":"Error: fixture"},{"kind":"junit","file":"web/src/nokey.test.tsx","test":"no key"}]}`
	const junitSingle = `{"failure_items":[{"kind":"junit","test_key":"ju-only-c","file":"web/src/only.test.tsx","test":"single goal"},{"kind":"go_package","test_key":"gopkg","package":"example.org/one","test":"[build failed]"}]}`
	const other = `{"failure_items":[{"kind":"go_test","test_key":"other","package":"example.org/two","test":"TestParent/child"},
		{"kind":"command","package":"example.org/one","test":"TestParent/child"},{"kind":"go_package","test_key":"gopkg","package":"example.org/one","test":"[build failed]"}]}`
	const old = `{"output":"--- FAIL: TestParent (0.00s)\n--- FAIL: TestParent/child (0.00s)\n--- FAIL: TestSummaryOnly (0.00s)"}`
	check := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", Status: "failed", Failure: graph.GateFailed, Result: leaf})
	gate := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: leaf})
	merged := retroRunRow(t, s, Run{GoalID: "G-2", TaskID: "T-2", Stage: "gate", Status: "failed", Failure: graph.MergedGateFailed, Result: leaf})
	juRunA := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: junitA})
	juRunB := retroRunRow(t, s, Run{GoalID: "G-2", TaskID: "T-2", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: junitA})
	retroRunRow(t, s, Run{GoalID: "G-3", TaskID: "T-3", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: junitSingle})
	retroRunRow(t, s, Run{GoalID: "G-3", TaskID: "T-3", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: other})
	retroRunRow(t, s, Run{GoalID: "G-3", TaskID: "T-3", Stage: "gate", Status: "failed", Failure: graph.StoppedCheck, Result: leaf})
	for _, row := range tasks[:4] {
		if row.goal != "G-1" && row.goal != "G-4" {
			continue
		}
		retroRunRow(t, s, Run{GoalID: row.goal, TaskID: row.task, Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: old})
	}
	for i, row := range tasks[:2] {
		result := fmt.Sprintf(`{"failure_items":[{"kind":"go_test","test_key":"raw-%d","package":"m/pkg","test":"TestX/"}]}`, i)
		retroRunRow(t, s, Run{GoalID: row.goal, TaskID: row.task, Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: result})
	}
	for i, row := range tasks[:2] {
		result := fmt.Sprintf(`{"failure_items":[{"kind":"junit","test_key":"ju-raw-%d","file":"web/src/a.test.tsx","test":"same display"}]}`, i)
		retroRunRow(t, s, Run{GoalID: row.goal, TaskID: row.task, Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: result})
	}
	testA := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: `{"failure_items":[
		{"kind":"test","test_key":"tst-file","loop_key":"reason-1","file":"web/src/board.test.tsx","test":"Board > renders"},
		{"kind":"test","test_key":"tst-pkg","loop_key":"reason-a","package":"example.org/one","test":"TestRunnerCase"},
		{"kind":"test","test_key":"tst-bare","loop_key":"reason-x","test":"bare case"},
		{"kind":"test","file":"web/src/nokey.test.tsx","test":"missing test key"}
	]}`})
	testB := retroRunRow(t, s, Run{GoalID: "G-2", TaskID: "T-2", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: `{"failure_items":[
		{"kind":"test","test_key":"tst-file","loop_key":"reason-2","file":"web/src/board.test.tsx","test":"Board > renders"},
		{"kind":"test","test_key":"tst-pkg","loop_key":"reason-b","package":"example.org/one","test":"TestRunnerCase"},
		{"kind":"test","test_key":"tst-bare","loop_key":"reason-y","test":"bare case"}
	]}`})
	retroRunRow(t, s, Run{GoalID: "G-3", TaskID: "T-3", Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: `{"failure_items":[{"kind":"test","test_key":"tst-only-c","loop_key":"reason-c","file":"web/src/only.test.tsx","test":"single goal"}]}`})
	for i, row := range tasks[:2] {
		result := fmt.Sprintf(`{"failure_items":[{"kind":"test","test_key":"tst-raw-%d","loop_key":"same-lk","file":"web/src/a.test.tsx","test":"same display"}]}`, i)
		retroRunRow(t, s, Run{GoalID: row.goal, TaskID: row.task, Stage: "gate", Status: "failed", Failure: graph.GateFailed, Result: result})
	}
	m := retroRead(t, s)
	wantMetrics := map[string][]int64{
		"test_failed_goals@example.org/one TestParent/child [leaf]":           {check, gate, merged},
		"test_failed_goals@web/src/board.test.tsx renders board [ju1]":        {juRunA, juRunB},
		"test_failed_goals@Error: fixture [ju-outside]":                       {juRunA, juRunB},
		"test_failed_goals@web/src/board.test.tsx Board > renders [tst-file]": {testA, testB},
		"test_failed_goals@example.org/one TestRunnerCase [tst-pkg]":          {testA, testB},
		"test_failed_goals@bare case [tst-bare]":                              {testA, testB},
	}
	for metric, ids := range wantMetrics {
		retroValue(t, m, metric, 2)
		retroIDs(t, m, metric, ids...)
	}
	for key := range m.Values {
		if strings.HasPrefix(key, "test_failed_goals@") && wantMetrics[key] == nil {
			t.Errorf("unexpected test failure metric: %s", key)
		}
	}
}

func checkRetroTaskMetrics(t *testing.T) {
	t.Run("full history and review completion", func(t *testing.T) {
		s := newStore(t)
		retroTaskRow(t, s, "G-1", "T-1", "done", 1, `["core/"]`)
		retroTaskRow(t, s, "G-1", "T-2", "done", 2, `["docs/"]`)
		retroTaskRow(t, s, "G-1", "T-3", "ready", 3, `["x"]`)
		retroTaskRow(t, s, "G-2", "T-4", "done", 4, `[]`)
		if _, err := s.db.Exec(`UPDATE goals SET compare=1 WHERE id='G-2'`); err != nil {
			t.Fatal(err)
		}
		first := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", StartedAt: retroAt(-1440)})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", StartedAt: retroAt(0)})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", Round: 1, Status: "failed", Failure: graph.ReviewRejected, Result: `{"findings":[{"reraises":1},{"reraises":0}]}`})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "review", Round: 3, Result: `{"findings":[{"reraises":2}]}`})
		for _, failure := range []graph.Failure{graph.GateFailed, graph.MergedGateFailed, graph.StoppedCheck} {
			retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "gate", Status: "failed", Failure: failure})
		}
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", Status: "failed", Failure: graph.MergedGateFailed})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", Status: "failed", Failure: graph.StoppedCheck})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", FinishedAt: retroAt(60)})
		last := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "merge", FinishedAt: retroAt(120)})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "goal_review", FinishedAt: retroAt(300)})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-2", Stage: "prepare"})
		retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-2", Stage: "goal_review", FinishedAt: retroAt(180)})
		for _, row := range []struct{ goal, task string }{{"G-1", "T-3"}, {"G-2", "T-4"}} {
			retroRunRow(t, s, Run{GoalID: row.goal, TaskID: row.task, Stage: "merge", FinishedAt: retroAt(60)})
		}
		m := retroRead(t, s)
		for key, want := range map[string]float64{"tasks_done": 2, "task_wall_h@G-1/T-1": 26, "task_wall_h@G-1/T-2": 3, "task_wall_h.p50": 14.5, "task_wall_h.max": 26, "implement_runs@G-1/T-1": 2, "gate_failed@G-1/T-1": 2, "review_rejected@G-1/T-1": 1, "review_rounds@G-1/T-1": 3, "review_rounds.p50": 3, "reraises@G-1/T-1": 2} {
			retroValue(t, m, key, want)
		}
		retroIDs(t, m, "task_wall_h@G-1/T-1", first, last)
		if _, ok := m.Values["task_wall_h@G-1/T-3"]; ok {
			t.Fatal("unfinished task counted")
		}
		if _, ok := m.Values["merge_failed@stopped_check"]; ok {
			t.Fatal("stopped_check merge counted in retro")
		}
	})
	t.Run("top ten and evidence cap", func(t *testing.T) {
		s := newStore(t)
		for i := 0; i < 12; i++ {
			id := fmt.Sprintf("T-%d", i+1)
			retroTaskRow(t, s, "G-1", id, "done", i+1, `["x"]`)
			for j := 0; j < 25; j++ {
				retroRunRow(t, s, Run{GoalID: "G-1", TaskID: id, Stage: "implement", StartedAt: retroAt(-60)})
			}
			retroRunRow(t, s, Run{GoalID: "G-1", TaskID: id, Stage: "merge", FinishedAt: retroAt(60)})
		}
		m := retroRead(t, s)
		retroValue(t, m, "tasks_done", 12)
		retroValue(t, m, "task_wall_h.p50", 2)
		for i := 0; i < 12; i++ {
			key := fmt.Sprintf("task_wall_h@G-1/T-%d", i+1)
			_, ok := m.Values[key]
			if ok != (i < 10) {
				t.Errorf("top ten: %s present=%v", key, ok)
			}
		}
		ids := m.Values["implement_runs@G-1/T-1"].Runs
		if len(ids) != 20 || ids[0] != 1 || ids[19] != 20 {
			t.Fatalf("evidence cap/order: %v", ids)
		}
	})
}

func checkAttemptLedgerSplitsExecutions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		first   []Run
		count   int
		outcome string
	}{
		{"retry", []Run{{Stage: "prepare"}, {Stage: "implement", Round: 2, Status: "failed", Failure: graph.GateFailed}}, 2, "gate_failed"},
		{"interrupted prepare", []Run{{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted}}, 1, "merged"},
		{"failed prepare", []Run{{Stage: "prepare", Status: "failed", Failure: graph.InternalError}}, 2, "internal_error"},
		{"ordinary", nil, 1, "merged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", "done", 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=1"); err != nil {
				t.Fatal(err)
			}
			runs := append([]Run{}, tc.first...)
			runs = append(runs, Run{Stage: "prepare"})
			usage := map[int]Usage{len(runs): {Input: 200, Output: 20}}
			if tc.name == "retry" {
				usage[1] = Usage{Input: 100, Output: 10}
			}
			runs = append(runs, Run{Stage: "implement", Round: 1}, Run{Stage: "capture"}, Run{Stage: "gate"}, Run{Stage: "review"}, Run{Stage: "merge"})
			for i, r := range runs {
				r.GoalID, r.TaskID, r.Attempt = "G-1", "T-1", 1
				r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
				id := ledgerRun(t, s, r)
				if tokens, ok := usage[i]; ok {
					recordUsage(t, s, id, tokens, r.FinishedAt)
				}
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			ledgerEqual(t, len(rows), tc.count)
			ledgerEqual(t, []any{rows[0].Execution, rows[0].Outcome}, []any{1, tc.outcome})
			last := rows[len(rows)-1]
			ledgerEqual(t, []any{last.Execution, last.Outcome, last.Rounds, last.Questions, last.Finished}, []any{tc.count, "merged", 1, 0, true})
			if tc.count == 2 {
				ledgerEqual(t, []any{last.Implement.Input, last.WallMin, rows[0].WallMin}, []any{200, 6.0, float64(len(tc.first))})
			}
			if tc.name == "retry" {
				ledgerEqual(t, []any{rows[0].Implement.Input, rows[0].Implement.Output, rows[0].Finished}, []any{100, 10, true})
			}
			if tc.name == "failed prepare" {
				ledgerEqual(t, []any{rows[0].Rounds, rows[0].Implement}, []any{0, Usage{}})
			}
			if tc.count == 1 {
				ledgerEqual(t, []any{last.FirstRun, last.WallMin}, []any{ledgerAt(0), float64(len(runs))})
			}
		})
	}
	t.Run("finished", checkExecutionFinished)
}

func checkAttemptLedgerCompareRows(t *testing.T) {
	for _, tc := range []struct {
		name, meta, want string
		runs             []Run
	}{
		{"compare pass", `{"source":"G-9/T-9","arm":"a"}`, "passed", []Run{{Stage: "review", Status: "failed", Failure: graph.ReviewRejected}, {Stage: "review"}}},
		{"last review fails", `{"source":"G-9/T-9","arm":"b"}`, "review_rejected", []Run{{Stage: "review"}, {Stage: "review", Status: "failed", Failure: graph.ReviewRejected}}},
		{"last review running", `{"source":"G-9/T-9","arm":"b"}`, "open", []Run{{Stage: "review"}, {Stage: "review", Status: "running"}}},
		{"last review interrupted", `{"source":"G-9/T-9","arm":"b"}`, "open", []Run{{Stage: "review"}, {Stage: "review", Status: "interrupted", Failure: graph.Interrupted}}},
		{"pass precedes merge rule", `{"source":"G-9/T-9","arm":"a"}`, "passed", []Run{{Stage: "review"}, {Stage: "merge"}}},
		{"compare no review", `{"source":"G-9/T-9","arm":"a"}`, "gate_failed", []Run{{Stage: "gate", Status: "failed", Failure: graph.GateFailed}}},
		{"ordinary merged", "", "merged", []Run{{Stage: "review"}, {Stage: "merge"}}},
		{"ordinary reviewed", "", "open", []Run{{Stage: "review"}}},
		{"ordinary stopped_check", "", "open", []Run{{Stage: "gate", Status: "failed", Failure: graph.StoppedCheck}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", "running", 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET compare=?,attempt=1 WHERE goal_id='G-1'", tc.meta); err != nil {
				t.Fatal(err)
			}
			for i, r := range tc.runs {
				r.GoalID, r.TaskID, r.Attempt = "G-1", "T-1", 1
				r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
				ledgerRun(t, s, r)
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(300))
			if len(rows) != 1 || rows[0].Outcome != tc.want {
				t.Fatalf("rows: %+v; want %s", rows, tc.want)
			}
			if tc.meta == "" {
				if rows[0].Source != "" || rows[0].Arm != "" {
					t.Fatalf("ordinary labels: %+v", rows[0])
				}
			} else {
				var labels struct{ Source, Arm string }
				if err := json.Unmarshal([]byte(tc.meta), &labels); err != nil {
					t.Fatal(err)
				}
				if rows[0].Source != labels.Source || rows[0].Arm != labels.Arm {
					t.Fatalf("compare labels: %+v", rows[0])
				}
			}
			data, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			var decoded []AttemptRow
			if err := json.Unmarshal(data, &decoded); err != nil || !reflect.DeepEqual(rows, decoded) {
				t.Fatalf("JSON round trip: %+v %v", decoded, err)
			}
		})
	}
}

func checkAttemptLedgerLaneTokens(t *testing.T) {
	want := laneLedgerRows(t, false)
	if len(want) != 3 {
		t.Fatalf("parent executions: %+v", want)
	}
	ledgerEqual(t, []any{want[0].Execution, want[0].Outcome, want[0].Finished, want[0].FirstRun, want[0].LastRun}, []any{1, "gate_failed", true, ledgerAt(0), ledgerAt(300)})
	ledgerEqual(t, []any{want[2].Execution, want[2].Outcome, want[2].Finished}, []any{2, "open", false})
	// Two lanes per implement parent; other fields must match the parent-only ledger.
	for i, extra := range []Usage{{Input: 80, CachedInput: 40, Output: 8}, {Input: 40, CachedInput: 20, Output: 4}, {Input: 80, CachedInput: 40, Output: 8}} {
		want[i].Implement.Input += extra.Input
		want[i].Implement.CachedInput += extra.CachedInput
		want[i].Implement.Output += extra.Output
		want[i].Lanes = []int{4, 2, 2}[i]
	}
	ledgerEqual(t, laneLedgerRows(t, true), want)
}

func laneLedgerRows(t *testing.T, lanes bool) []AttemptRow {
	s := newStore(t)
	for i, task := range []string{"T-1", "T-2"} {
		retroTaskRow(t, s, "G-1", task, "running", i+1, `[]`)
	}
	if _, err := s.db.Exec("UPDATE tasks SET attempt=1 WHERE goal_id='G-1'"); err != nil {
		t.Fatal(err)
	}
	for i, r := range []Run{
		{TaskID: "T-1", Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
		{TaskID: "T-1", Stage: "implement", Round: 1, Status: "interrupted", Failure: graph.Interrupted},
		{TaskID: "T-2", Stage: "implement", Round: 1},
		{TaskID: "T-1", Stage: "prepare"},
		{TaskID: "T-1", Stage: "implement", Round: 2, Status: "failed", Failure: graph.GateFailed},
		{TaskID: "T-1", Stage: "prepare"},
		{TaskID: "T-1", Stage: "implement", Round: 1, Model: "codex/parent"},
		{TaskID: "T-1", Stage: "review", Result: `{"findings":[{},{}]}`},
	} {
		r.GoalID, r.Attempt = "G-1", 1
		r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
		id := ledgerRun(t, s, r)
		tokens := map[int]Usage{1: {Input: 10, CachedInput: 5, Output: 1}, 2: {Input: 20, CachedInput: 10, Output: 2}, 4: {Input: 30, CachedInput: 15, Output: 3}, 6: {Input: 40, CachedInput: 20, Output: 4}}[i]
		recordUsage(t, s, id, tokens, r.FinishedAt)
		if !lanes || r.Stage != "implement" {
			continue
		}
		for _, status := range []string{"succeeded", "failed"} {
			lane := Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: id, Attempt: 1, Round: 9, Stage: "implement", Status: status, Model: "codex/lane", StartedAt: ledgerAt(-60), FinishedAt: ledgerAt(900)}
			if status == "failed" {
				lane.Failure = graph.NoProgress
			}
			recordUsage(t, s, ledgerRun(t, s, lane), tokens, lane.FinishedAt)
		}
	}
	for task, count := range map[string]int{"T-1": 7, "T-2": 1} {
		runs, err := s.Runs(context.Background(), graph.TaskRef{GoalID: "G-1", ID: task}, nil)
		if err != nil || len(runs) != count {
			t.Fatalf("parent runs %s: %+v, %v; want %d", task, runs, err, count)
		}
	}
	return ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
}

func checkGradeMeasurements(t *testing.T) {
	for _, tc := range []struct {
		name, status, result, verdict string
		blocking                      int
		lines                         *int
	}{
		{name: "pass zero lines", status: "succeeded", result: `{"verdict":"pass","lines":0}`, verdict: "pass", lines: new(int)},
		{name: "blocking", status: "succeeded", result: `{"verdict":"changes_requested","lines":14,"findings":[{"severity":"blocking"},{"severity":"advisory"}]}`, verdict: "changes_requested", blocking: 1, lines: newInt(14)},
		{name: "failed", status: "failed", result: `{"verdict":"pass","lines":99}`},
		{name: "interrupted", status: "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", "done", 1, `[]`)
			ledgerRun(t, s, Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "implement", StartedAt: ledgerAt(0), FinishedAt: ledgerAt(60)})
			ledgerRun(t, s, Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "merge", StartedAt: ledgerAt(60), FinishedAt: ledgerAt(120)})
			want := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			failure := graph.InternalError
			if tc.status == "succeeded" {
				failure = ""
			}
			if tc.status == "interrupted" {
				failure = graph.Interrupted
			}
			grade := Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "grade", Round: 9, Status: tc.status, Failure: failure, Result: tc.result, StartedAt: ledgerAt(300), FinishedAt: ledgerAt(400)}
			id := ledgerRun(t, s, grade)
			tokens := Usage{Input: 200, CachedInput: 100, Output: 20}
			recordUsage(t, s, id, tokens, ledgerAt(400))
			want[0].GradeVerdict, want[0].GradeBlocking, want[0].GradeLines, want[0].Grade = tc.verdict, tc.blocking, tc.lines, tokens
			ledgerEqual(t, ledgerRead(t, s, ledgerAt(0), ledgerAt(600)), want)
			m := retroRead(t, s)
			for _, key := range []string{"tokens_m@grade", "cached_pct@grade", "aux_failed@grade", "interrupted@grade"} {
				if _, ok := m.Values[key]; ok {
					t.Fatalf("grade entered retro metric %s", key)
				}
			}
			if _, err := s.db.Exec("UPDATE runs SET status='running',finished_at=NULL WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
			latest, err := s.LatestTaskRuns(context.Background())
			if err != nil || len(latest) != 0 {
				t.Fatalf("grade entered current stage: %+v %v", latest, err)
			}
			usage, err := s.Usage(context.Background(), "G-1")
			if err != nil || len(usage) != 1 || usage[0].Input != 200 || usage[0].Output != 20 || usage[0].Cached != 100 {
				t.Fatalf("grade usage missing: %+v %v", usage, err)
			}
		})
	}
}

func newInt(value int) *int { return &value }

func checkPendingGrades(t *testing.T) {
	for _, tc := range []struct {
		name, meta, status string
		runs               []Run
		pending            bool
	}{
		{name: "done", meta: `{"grader":{}}`, status: "done", pending: true},
		{name: "not done", meta: `{"grader":{}}`, status: "running"},
		{name: "no grader", meta: `{"arm":"a"}`, status: "done"},
		{name: "ordinary", status: "done"},
		{name: "success", meta: `{"grader":{}}`, status: "done", runs: []Run{{Status: "succeeded"}}},
		{name: "missing candidate", meta: `{"grader":{}}`, status: "done", runs: []Run{{Status: "failed", Result: `{"unavailable":true}`}}},
		{name: "one failure", meta: `{"grader":{}}`, status: "done", runs: []Run{{Status: "failed"}}, pending: true},
		{name: "two failures", meta: `{"grader":{}}`, status: "done", runs: []Run{{Status: "failed"}, {Status: "failed"}}},
		{name: "interrupted", meta: `{"grader":{}}`, status: "done", runs: []Run{{Status: "interrupted"}, {Status: "failed", Failure: graph.Interrupted}}, pending: true},
		{name: "prior attempt", meta: `{"grader":{}}`, status: "done", runs: []Run{{Status: "succeeded", Attempt: 1}}, pending: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", tc.status, 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=2,compare=? WHERE goal_id='G-1'", tc.meta); err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.runs {
				r.GoalID, r.TaskID, r.Stage = "G-1", "T-1", "grade"
				if r.Attempt == 0 {
					r.Attempt = 2
				}
				ledgerRun(t, s, r)
			}
			pending, err := s.PendingGrades(context.Background())
			if err != nil || (len(pending) == 1) != tc.pending {
				t.Fatalf("pending: %+v %v; want %v", pending, err, tc.pending)
			}
		})
	}
}

func checkCauseLedger(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "done", 1, `[]`)
	parent := ledgerRun(t, s, Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "implement", StartedAt: ledgerAt(0), FinishedAt: ledgerAt(60)})
	want := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
	usage := Usage{Input: 300, CachedInput: 200, Output: 20}
	child := ledgerRun(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: parent, Attempt: 1, Stage: "review", Result: `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false}]}`, StartedAt: ledgerAt(200), FinishedAt: ledgerAt(900)})
	recordUsage(t, s, child, usage, ledgerAt(900))
	want[0].Review, want[0].CauseFixed, want[0].CauseUnresolved = usage, 2, 1
	ledgerEqual(t, ledgerRead(t, s, ledgerAt(0), ledgerAt(600)), want)
}

func checkGradeSchema(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	if _, err := s.db.Exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at)
	 VALUES(200,?,?,2,1,'gate','running','2026-01-01T00:00:00Z'); DELETE FROM runs WHERE id=200`, ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: "grade", StartedAt: ledgerAt(0)})
	if err != nil || id <= 200 {
		t.Fatalf("grade insert: %d %v", id, err)
	}
	if _, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "grade", StartedAt: ledgerAt(0)}); err == nil {
		t.Fatal("grade accepted zero attempt")
	}
}

func ledgerAt(seconds int) time.Time {
	return time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC).Add(time.Duration(seconds) * time.Second)
}

func ledgerRead(t *testing.T, s *Store, since, until time.Time) []AttemptRow {
	rows, err := s.AttemptLedger(context.Background(), since, until)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func ledgerRun(t *testing.T, s *Store, r Run) int64 {
	id := retroRunRow(t, s, r)
	if _, err := s.db.Exec("UPDATE runs SET model=? WHERE id=?", r.Model, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func checkExecutionFinished(t *testing.T) {
	for _, status := range []string{"running", "ready", "pending", "blocked", "done"} {
		t.Run(status, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "G-1", "T-1", status, 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=2"); err != nil {
				t.Fatal(err)
			}
			for i, r := range []Run{
				{Attempt: 1, Stage: "implement", Status: "failed", Failure: graph.GateFailed},
				{Attempt: 2, Stage: "prepare"},
				{Attempt: 2, Stage: "implement", Status: "failed", Failure: graph.Failure("needs_input")},
				{Attempt: 2, Stage: "prepare"},
				{Attempt: 2, Stage: "review", Status: "failed", Failure: graph.ReviewRejected},
				{Attempt: 2, Stage: "implement", Round: 2, Status: "running"},
			} {
				r.GoalID, r.TaskID, r.StartedAt = "G-1", "T-1", ledgerAt(i*60)
				ledgerRun(t, s, r)
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			finished := status == "blocked" || status == "done"
			if len(rows) != 3 || !rows[0].Finished || !rows[1].Finished || rows[2].Finished != finished || rows[2].Outcome != "review_rejected" {
				t.Fatalf("finished: %+v", rows)
			}
		})
	}
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "blocked", 1, `[]`)
	if _, err := s.db.Exec("UPDATE tasks SET attempt=1"); err != nil {
		t.Fatal(err)
	}
	ledgerRun(t, s, Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "implement", Status: "failed", Failure: graph.Failure("needs_input")})
	rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
	if len(rows) != 1 || !rows[0].Finished || rows[0].Outcome != "needs_input" {
		t.Fatalf("blocked: %+v", rows)
	}
}

func ledgerEqual(t *testing.T, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v; want %+v", got, want)
	}
}

func retroRunRow(t *testing.T, s *Store, r Run) int64 {
	if r.StartedAt.IsZero() {
		r.StartedAt = retroAt(0)
	}
	if r.Status == "" {
		r.Status = "succeeded"
	}
	var finished any
	if !r.FinishedAt.IsZero() {
		finished = timestamp(r.FinishedAt)
	} else if r.Status != "running" {
		finished = timestamp(r.StartedAt)
	}
	res, err := s.db.Exec(`INSERT INTO runs(goal_id,task_id,stage,attempt,round,status,failure,started_at,finished_at,base_commit,candidate_commit,result,parent_run) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,NULLIF(?,0))`, r.GoalID, r.TaskID, r.Stage, r.Attempt, r.Round, r.Status, string(r.Failure), timestamp(r.StartedAt), finished, r.BaseCommit, r.CandidateCommit, r.Result, r.ParentRun)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func retroAt(minutes int) time.Time {
	return time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

func retroTaskRow(t *testing.T, s *Store, goal, id, status string, _ int, touches string) {
	t.Helper()
	goalSeq, ok := graph.ParseGoalID(goal)
	if !ok {
		t.Fatalf("invalid goal id %q", goal)
	}
	taskSeq, ok := graph.ParseTaskID(id)
	if !ok {
		t.Fatalf("invalid task id %q", id)
	}
	if _, err := s.db.Exec(`INSERT INTO goals(id,seq,title,spec,created_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, goal, goalSeq, goal, "spec", timestamp(retroAt(-3000))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,seq,created_at,updated_at,touches) VALUES(?,?,?,?,?,?,?,?,?)`, goal, id, id, "spec", status, taskSeq, timestamp(retroAt(0)), timestamp(retroAt(0)), touches); err != nil {
		t.Fatal(err)
	}
}

func retroValue(t *testing.T, m Metrics, key string, want float64) {
	got, ok := m.Values[key]
	if !ok || got.Value != want {
		t.Errorf("%s = %+v (present %v), want %v", key, got, ok, want)
	}
}

func retroRead(t *testing.T, s *Store, shared ...string) Metrics {
	m, err := s.RetroMetrics(context.Background(), retroAt(0), retroAt(600), shared)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func retroIDs(t *testing.T, m Metrics, key string, want ...int64) {
	got, ok := m.Values[key]
	if !ok || !reflect.DeepEqual(got.Runs, append([]int64{}, want...)) {
		t.Errorf("%s runs = %v, want %v", key, got.Runs, want)
	}
}
