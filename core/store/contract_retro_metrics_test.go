package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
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
	retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
	retroTaskRow(t, s, "g", "other", "done", 2, `[]`)
	retroTaskRow(t, s, "g", "goal-review", "ready", 3, `[]`)
	if _, err := s.db.Exec(`UPDATE tasks SET merged_commit='landed' WHERE goal_id='g' AND id='work'`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Run{
		{Stage: "review", Attempt: 1},
		{Stage: "merge", Attempt: 1, Result: `{"new":"old"}`},
		{Stage: "prepare", Attempt: 2},
		{Stage: "review", Attempt: 2},
	} {
		r.GoalID, r.TaskID, r.StartedAt = "g", "work", retroAt(-30)
		retroRunRow(t, s, r)
	}
	passed := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Attempt: 2, StartedAt: retroAt(-20)})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Attempt: 2, Status: "failed", Failure: graph.ReviewRejected, StartedAt: retroAt(-19)})
	retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: passed, Attempt: 2, StartedAt: retroAt(-18)})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", Attempt: 2, StartedAt: retroAt(-10), Result: `{"new":"landed"}`})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Attempt: 3, StartedAt: retroAt(-5)})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", Attempt: 3, StartedAt: retroAt(-4), Result: `{"new":"other"}`})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", Attempt: 3, StartedAt: retroAt(-3), Status: "failed", Result: `{"new":"landed"}`})
	for _, row := range []struct {
		id, defect string
		at         int
	}{
		{"fix-first", "g/work", 0}, {"fix-last", "g/work", 599},
		{"fix-before", "g/work", -1}, {"fix-until", "g/work", 600},
		{"spec-change", "", 10}, {"no-review", "g/other", 10},
	} {
		if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,created_at,defect_of) VALUES(?,?,'spec',?,?)`, row.id, row.id, timestamp(retroAt(row.at)), row.defect); err != nil {
			t.Fatal(err)
		}
	}
	result := fmt.Sprintf(`{"missed":[{"finding":1,"task":"work","review_run":%d},{"finding":2,"task":"work","review_run":0},{"finding":3,"task":"other","review_run":0}]}`, passed)
	for _, end := range []int{-1, 0, 600} {
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "goal-review", Stage: "goal_review", StartedAt: retroAt(-2), FinishedAt: retroAt(end), Status: "failed", Failure: graph.ReviewRejected, Result: result})
	}
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "goal-review", Stage: "goal_review", Result: `{"verdict":"pass"}`})
	m := retroRead(t, s)
	retroValue(t, m, "review_missed@g/work", 4)
	retroIDs(t, m, "review_missed@g/work", passed)
	retroValue(t, m, "review_missed@g/other", 2)
	if runs := m.Values["review_missed@g/other"].Runs; len(runs) != 0 {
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
			retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
			if _, err := s.db.Exec(`UPDATE tasks SET merged_commit='landed' WHERE goal_id='g' AND id='work'`); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,created_at,defect_of) VALUES('fix','fix','spec',?,'g/work')`, timestamp(retroAt(0))); err != nil {
				t.Fatal(err)
			}
			parent := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement", Attempt: 1})
			for _, r := range tc.runs {
				r.GoalID, r.TaskID = "g", "work"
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
			retroValue(t, m, "review_missed@g/work", 1)
			if ids := m.Values["review_missed@g/work"].Runs; len(ids) != 0 {
				t.Fatalf("review outside merge boundary selected: %v", ids)
			}
		})
	}
}

func checkRetroLateFindings(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "work", "ready", 1, `[]`)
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
		r.GoalID, r.TaskID, r.Stage = "g", "work", "review"
		r.Status, r.Failure = "failed", graph.ReviewRejected
		id := retroRunRow(t, s, r)
		if row.count {
			ids = append(ids, id)
		}
	}
	m := retroRead(t, s)
	retroValue(t, m, "review_late@g/work", 3)
	retroIDs(t, m, "review_late@g/work", ids...)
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
		{"other task", 10, []Run{{TaskID: "other", Stage: "review", Result: reviewPrior}}, 0, false},
		{"before period", -1, []Run{{Stage: "review", Result: reviewPrior}}, 0, false},
		{"until excluded", 600, []Run{{Stage: "review", StartedAt: retroAt(601), Result: reviewPrior}}, 0, false},
		{"since included", 0, []Run{{Stage: "review", Result: reviewPrior}}, 0.67, true},
		{"review beyond period", 599, []Run{{Stage: "review", StartedAt: retroAt(601), Result: reviewPrior}}, 0.67, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "g", "work", "ready", 1, `[]`)
			retroTaskRow(t, s, "g", "other", "ready", 2, `[]`)
			parent := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement", Attempt: 1})
			cause := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: parent, Attempt: 1, Round: 2, StartedAt: retroAt(tc.at), FinishedAt: retroAt(tc.at + 1), Result: causePrior})
			for i, r := range tc.tail {
				r.GoalID = "g"
				if r.TaskID == "" {
					r.TaskID = "work"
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
	retroTaskRow(t, s, "g", "work", "ready", 1, `[]`)
	parent := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement"})
	first := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: parent, StartedAt: retroAt(10), Result: `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false}]}`})
	second := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: parent, StartedAt: retroAt(11), Result: `{"prior":[{"finding":3,"resolved":false}]}`})
	result := `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false},{"finding":3,"resolved":true}]}`
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", StartedAt: retroAt(5), Result: result})
	independent := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", StartedAt: retroAt(20), Result: result})
	retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "review", ParentRun: independent, StartedAt: retroAt(25), Result: result})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", StartedAt: retroAt(30), Result: result})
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
		{"RetroWaitEpisodes", checkRetroWaitEpisodes},
		{"AcceptedHumanQuestions", checkRetroQuestions},
		{"ParentTriggerRejected", checkParentTriggerRejected},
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

func checkRetroTaskMetrics(t *testing.T) {
	t.Run("full history and review completion", func(t *testing.T) {
		s := newStore(t)
		retroTaskRow(t, s, "g", "work", "done", 1, `["core/"]`)
		retroTaskRow(t, s, "g", "review-only", "done", 2, `["docs/"]`)
		retroTaskRow(t, s, "g", "unfinished", "ready", 3, `["x"]`)
		retroTaskRow(t, s, "theora-custom", "t", "done", 4, `[]`)
		first := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement", StartedAt: retroAt(-1440)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement", StartedAt: retroAt(0)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Round: 1, Status: "failed", Failure: graph.ReviewRejected, Result: `{"findings":[{"reraises":1},{"reraises":0}]}`})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Round: 3, Result: `{"findings":[{"reraises":2}]}`})
		for _, failure := range []graph.Failure{graph.GateFailed, graph.MergedGateFailed} {
			retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "gate", Status: "failed", Failure: failure})
		}
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", Status: "failed", Failure: graph.MergedGateFailed})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", FinishedAt: retroAt(60)})
		last := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", FinishedAt: retroAt(120)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "goal_review", FinishedAt: retroAt(300)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "review-only", Stage: "prepare"})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "review-only", Stage: "goal_review", FinishedAt: retroAt(180)})
		for _, goal := range []string{"g", "theora-custom"} {
			task := "unfinished"
			if goal != "g" {
				task = "t"
			}
			retroRunRow(t, s, Run{GoalID: goal, TaskID: task, Stage: "merge", FinishedAt: retroAt(60)})
		}
		m := retroRead(t, s)
		for key, want := range map[string]float64{"tasks_done": 2, "task_wall_h@g/work": 26, "task_wall_h@g/review-only": 3, "task_wall_h.p50": 14.5, "task_wall_h.max": 26, "implement_runs@g/work": 2, "gate_failed@g/work": 2, "review_rejected@g/work": 1, "review_rounds@g/work": 3, "review_rounds.p50": 3, "reraises@g/work": 2} {
			retroValue(t, m, key, want)
		}
		retroIDs(t, m, "task_wall_h@g/work", first, last)
		if _, ok := m.Values["task_wall_h@g/unfinished"]; ok {
			t.Fatal("unfinished task counted")
		}
	})
	t.Run("top ten and evidence cap", func(t *testing.T) {
		s := newStore(t)
		for i := 0; i < 12; i++ {
			id := fmt.Sprintf("t%02d", i)
			retroTaskRow(t, s, "g", id, "done", i+1, `["x"]`)
			for j := 0; j < 25; j++ {
				retroRunRow(t, s, Run{GoalID: "g", TaskID: id, Stage: "implement", StartedAt: retroAt(-60)})
			}
			retroRunRow(t, s, Run{GoalID: "g", TaskID: id, Stage: "merge", FinishedAt: retroAt(60)})
		}
		m := retroRead(t, s)
		retroValue(t, m, "tasks_done", 12)
		retroValue(t, m, "task_wall_h.p50", 2)
		for i := 0; i < 12; i++ {
			key := fmt.Sprintf("task_wall_h@g/t%02d", i)
			_, ok := m.Values[key]
			if ok != (i < 10) {
				t.Errorf("top ten: %s present=%v", key, ok)
			}
		}
		ids := m.Values["implement_runs@g/t00"].Runs
		if len(ids) != 20 || ids[0] != 1 || ids[19] != 20 {
			t.Fatalf("evidence cap/order: %v", ids)
		}
	})
}

type retroWaitCase struct {
	name, note          string
	human, parent, open bool
	runs                []Run
	end                 int
	noQuestion          bool
	segments            [6]float64
}

func checkRetroWaitEpisodes(t *testing.T) {
	for _, tc := range []retroWaitCase{
		{name: "answer", note: `{"operator_answer":{"by":"human"}}`, human: true},
		{name: "retry", note: `{"operator_action":{"by":"human","action":"retry"}}`, human: true},
		{name: "budget", note: `{"budget_grant":{"by":"human"}}`, human: true},
		{name: "lines", note: `{"line_grant":{"by":"human"}}`, human: true},
		{name: "tell", note: `{"operator_message":{"by":"human"}}`, segments: [6]float64{10, 10, 0, 40, 0, 0}},
		{name: "update", note: `{"operator_action":{"by":"human","action":"update_goal"}}`, segments: [6]float64{10, 10, 0, 40, 0, 0}},
		{name: "maestro", note: `{"operator_answer":{"by":"maestro"}}`, segments: [6]float64{10, 10, 0, 40, 0, 0}},
		{name: "parent", parent: true}, {name: "unfinished", open: true, segments: [6]float64{10, 10, 0, 560, 0, 0}},
		{name: "maestro answer", end: 55, segments: [6]float64{10, 5, 20, 0, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(35), Result: `{"action":"answer"}`},
		}},
		{name: "escalate", end: 55, segments: [6]float64{10, 5, 0, 20, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(35), Result: `{"action":"escalate"}`},
		}},
		{name: "reply", end: 55, segments: [6]float64{10, 5, 0, 20, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(35), Result: `{"action":"reply"}`},
		}},
		{name: "close goal", open: true, segments: [6]float64{10, 5, 0, 0, 0, 565}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(35), Result: `{"action":"close_goal"}`},
		}},
		{name: "no maestro", segments: [6]float64{0, 0, 0, 0, 60, 0}, runs: []Run{}},
		{name: "escalate start", noQuestion: true, segments: [6]float64{0, 5, 15, 20, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(40), Result: `{"action":"escalate"}`},
			{StartedAt: retroAt(60), FinishedAt: retroAt(65), Result: `{"action":"answer"}`},
		}},
		{name: "failed then answer", end: 60, segments: [6]float64{20, 10, 10, 0, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(35), Status: "failed"},
			{StartedAt: retroAt(45), FinishedAt: retroAt(50), Result: `{"action":"answer"}`},
		}},
		{name: "contained", segments: [6]float64{10, 30, 20, 0, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(60), Result: `{"action":"answer"}`},
			{StartedAt: retroAt(40), FinishedAt: retroAt(50), Status: "failed"},
		}},
		{name: "partial overlap", segments: [6]float64{10, 30, 0, 20, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(50), Result: `{"action":"answer"}`},
			{StartedAt: retroAt(40), FinishedAt: retroAt(60), Result: `{"action":"escalate"}`},
		}},
		{name: "equal ends", segments: [6]float64{10, 20, 30, 0, 0, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(50), Result: `{"action":"answer"}`},
			{StartedAt: retroAt(40), FinishedAt: retroAt(50), Result: `{"action":"escalate"}`},
		}},
		{name: "running at period end", open: true, segments: [6]float64{570, 10, 0, 0, 0, 0}, runs: []Run{
			{StartedAt: retroAt(590), Status: "running"},
		}},
		{name: "parent run", segments: [6]float64{0, 0, 0, 0, 60, 0}, runs: []Run{
			{StartedAt: retroAt(30), FinishedAt: retroAt(40)},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { retroWaitEpisode(t, tc) })
	}
}

func retroWaitEpisode(t *testing.T, tc retroWaitCase) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "t", "ready", 1, `["x"]`)
	if !tc.parent && !tc.noQuestion {
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "implement", StartedAt: retroAt(10), FinishedAt: retroAt(20), Status: "failed", Failure: graph.Failure("needs_input")})
	}
	id, maestroIDs := retroWaitMaestros(t, s, tc.runs, tc.parent || tc.name == "parent run")
	if tc.note != "" {
		if err := s.AppendEvent(context.Background(), id, "note", tc.note, retroAt(50)); err != nil {
			t.Fatal(err)
		}
	}
	if !tc.open {
		end := tc.end
		if end == 0 {
			end = 80
		}
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "prepare", StartedAt: retroAt(end)})
	}
	m := retroRead(t, s)
	human, maestro, count := float64(0), float64(60), float64(0)
	if tc.human {
		human, maestro, count = 60, 0, 1
	}
	if tc.parent {
		maestro = 0
	}
	if tc.open {
		maestro = 580
	}
	if tc.runs != nil {
		maestro = 0
		for _, minutes := range tc.segments {
			maestro += minutes
		}
	}
	retroWaitSegments(t, m, tc.segments, maestroIDs)
	retroValue(t, m, "human_waits", count)
	retroValue(t, m, "human_wait_min.sum", human)
	retroValue(t, m, "maestro_wait_min.sum", maestro)
	if tc.human {
		retroValue(t, m, "human_wait_min@g/t", 60)
	}
}

func checkParentTriggerRejected(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "t", "ready", 1, `[]`)
	id := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "maestro"})
	if err := s.RecordMaestroTrigger(context.Background(), id, "parent", 0, retroAt(0)); err == nil {
		t.Fatal("parent trigger accepted")
	}
	events, err := s.Events(context.Background(), id)
	if err != nil || len(events) != 0 {
		t.Fatalf("rejected trigger wrote events: %+v %v", events, err)
	}
}

func retroWaitMaestros(t *testing.T, s *Store, runs []Run, parent bool) (id int64, ids []int64) {
	if runs == nil {
		runs = []Run{{StartedAt: retroAt(30), FinishedAt: retroAt(40), Result: `{"action":"escalate"}`}}
	}
	for _, r := range runs {
		r.GoalID, r.TaskID, r.Stage = "g", "t", "maestro"
		id = retroRunRow(t, s, r)
		if parent {
			if _, err := s.db.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note','{"maestro_trigger":{"kind":"parent","message_seq":0}}')`, id, timestamp(r.StartedAt)); err != nil {
				t.Fatal(err)
			}
		} else {
			ids = append(ids, id)
		}
	}
	return id, ids
}

func retroWaitSegments(t *testing.T, m Metrics, want [6]float64, maestroIDs []int64) {
	var sum float64
	for i, name := range []string{"queue", "run", "after_answer", "after_escalate", "unanswered", "after_close"} {
		key := "maestro_" + name + "_min.sum"
		retroValue(t, m, key, want[i])
		metric := m.Values[key]
		sum += metric.Value
		if want[i] == 0 {
			if len(metric.Runs) != 0 {
				t.Errorf("%s: zero minutes have runs %v", key, metric.Runs)
			}
			continue
		}
		for _, id := range maestroIDs {
			if !slices.Contains(metric.Runs, id) {
				t.Errorf("%s: missing maestro run %d in %v", key, id, metric.Runs)
			}
		}
	}
	retroValue(t, m, "maestro_wait_min.sum", sum)
}

func checkAttemptLedgerSplitsExecutions(t *testing.T) {
	for _, tc := range []struct {
		name      string
		first     []Run
		count     int
		outcome   string
		questions int
	}{
		{"retry", []Run{{Stage: "prepare"}, {Stage: "implement", Round: 2, Status: "failed", Failure: graph.GateFailed, Usage: Usage{Input: 100, Output: 10}}}, 2, "gate_failed", 0},
		{"interrupted prepare", []Run{{Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted}}, 1, "merged", 0},
		{"failed prepare", []Run{{Stage: "prepare", Status: "failed", Failure: graph.InternalError}}, 2, "internal_error", 0},
		{"answer", []Run{{Stage: "prepare"}, {Stage: "implement", Round: 1, Status: "failed", Failure: graph.Failure("needs_input")}}, 1, "merged", 1},
		{"ordinary", nil, 1, "merged", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=1"); err != nil {
				t.Fatal(err)
			}
			runs := append([]Run{}, tc.first...)
			if tc.name != "answer" {
				runs = append(runs, Run{Stage: "prepare"})
			}
			runs = append(runs, Run{Stage: "implement", Round: 1, Usage: Usage{Input: 200, Output: 20}}, Run{Stage: "capture"}, Run{Stage: "gate"}, Run{Stage: "review"}, Run{Stage: "merge"})
			var question int64
			for i, r := range runs {
				r.GoalID, r.TaskID, r.Attempt = "g", "work", 1
				r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
				id := ledgerRun(t, s, r)
				if tc.name == "answer" && i == 2 {
					data, err := json.Marshal(map[string]int64{"continued_from": question})
					if err != nil {
						t.Fatal(err)
					}
					if err := s.AppendEvent(context.Background(), id, "note", string(data), r.StartedAt); err != nil {
						t.Fatal(err)
					}
				}
				if r.Failure == graph.Failure("needs_input") {
					question = id
				}
			}
			rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			ledgerEqual(t, len(rows), tc.count)
			ledgerEqual(t, []any{rows[0].Execution, rows[0].Outcome}, []any{1, tc.outcome})
			last := rows[len(rows)-1]
			ledgerEqual(t, []any{last.Execution, last.Outcome, last.Rounds, last.Questions, last.Finished}, []any{tc.count, "merged", 1, tc.questions, true})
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
		{"compare pass", `{"source":"original/work","arm":"a"}`, "passed", []Run{{Stage: "review", Status: "failed", Failure: graph.ReviewRejected}, {Stage: "review"}}},
		{"last review fails", `{"source":"original/work","arm":"b"}`, "review_rejected", []Run{{Stage: "review"}, {Stage: "review", Status: "failed", Failure: graph.ReviewRejected}}},
		{"last review running", `{"source":"original/work","arm":"b"}`, "open", []Run{{Stage: "review"}, {Stage: "review", Status: "running"}}},
		{"last review interrupted", `{"source":"original/work","arm":"b"}`, "open", []Run{{Stage: "review"}, {Stage: "review", Status: "interrupted", Failure: graph.Interrupted}}},
		{"pass precedes merge rule", `{"source":"original/work","arm":"a"}`, "passed", []Run{{Stage: "review"}, {Stage: "merge"}}},
		{"compare no review", `{"source":"original/work","arm":"a"}`, "gate_failed", []Run{{Stage: "gate", Status: "failed", Failure: graph.GateFailed}}},
		{"ordinary merged", "", "merged", []Run{{Stage: "review"}, {Stage: "merge"}}},
		{"ordinary reviewed", "", "open", []Run{{Stage: "review"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "theora-compare-x", "work", "running", 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET compare=?,attempt=1 WHERE goal_id='theora-compare-x'", tc.meta); err != nil {
				t.Fatal(err)
			}
			for i, r := range tc.runs {
				r.GoalID, r.TaskID, r.Attempt = "theora-compare-x", "work", 1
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
	for i, task := range []string{"z", "a"} {
		retroTaskRow(t, s, "g", task, "running", i+1, `[]`)
	}
	if _, err := s.db.Exec("UPDATE tasks SET attempt=1 WHERE goal_id='g'"); err != nil {
		t.Fatal(err)
	}
	for i, r := range []Run{
		{TaskID: "z", Stage: "prepare", Status: "interrupted", Failure: graph.Interrupted},
		{TaskID: "z", Stage: "implement", Round: 1, Status: "interrupted", Failure: graph.Interrupted, Usage: Usage{Input: 10, CachedInput: 5, Output: 1}},
		{TaskID: "a", Stage: "implement", Round: 1, Usage: Usage{Input: 20, CachedInput: 10, Output: 2}},
		{TaskID: "z", Stage: "prepare"},
		{TaskID: "z", Stage: "implement", Round: 2, Status: "failed", Failure: graph.GateFailed, Usage: Usage{Input: 30, CachedInput: 15, Output: 3}},
		{TaskID: "z", Stage: "prepare"},
		{TaskID: "z", Stage: "implement", Round: 1, Model: "codex/parent", Usage: Usage{Input: 40, CachedInput: 20, Output: 4}},
		{TaskID: "z", Stage: "review", Result: `{"findings":[{},{}]}`},
	} {
		r.GoalID, r.Attempt = "g", 1
		r.StartedAt, r.FinishedAt = ledgerAt(i*60), ledgerAt((i+1)*60)
		id := ledgerRun(t, s, r)
		if !lanes || r.Stage != "implement" {
			continue
		}
		for _, status := range []string{"succeeded", "failed"} {
			lane := Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: id, Attempt: 1, Round: 9, Stage: "implement", Status: status, Model: "codex/lane", Usage: r.Usage, StartedAt: ledgerAt(-60), FinishedAt: ledgerAt(900)}
			if status == "failed" {
				lane.Failure = graph.NoProgress
			}
			ledgerRun(t, s, lane)
		}
	}
	for task, count := range map[string]int{"z": 7, "a": 1} {
		runs, err := s.Runs(context.Background(), graph.TaskRef{GoalID: "g", ID: task}, nil)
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
			retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
			ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "implement", StartedAt: ledgerAt(0), FinishedAt: ledgerAt(60)})
			ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "merge", StartedAt: ledgerAt(60), FinishedAt: ledgerAt(120)})
			want := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
			failure := graph.InternalError
			if tc.status == "succeeded" {
				failure = ""
			}
			if tc.status == "interrupted" {
				failure = graph.Interrupted
			}
			grade := Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "grade", Round: 9, Status: tc.status, Failure: failure, Result: tc.result, Usage: Usage{Input: 200, CachedInput: 100, Output: 20}, StartedAt: ledgerAt(300), FinishedAt: ledgerAt(400)}
			id := ledgerRun(t, s, grade)
			want[0].GradeVerdict, want[0].GradeBlocking, want[0].GradeLines, want[0].Grade = tc.verdict, tc.blocking, tc.lines, grade.Usage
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
			usage, err := s.Usage(context.Background(), "g")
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
			retroTaskRow(t, s, "g", "work", tc.status, 1, `[]`)
			if _, err := s.db.Exec("UPDATE tasks SET attempt=2,compare=? WHERE goal_id='g'", tc.meta); err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.runs {
				r.GoalID, r.TaskID, r.Stage = "g", "work", "grade"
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
	retroTaskRow(t, s, "g", "work", "done", 1, `[]`)
	parent := ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "implement", StartedAt: ledgerAt(0), FinishedAt: ledgerAt(60)})
	want := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
	usage := Usage{Input: 300, CachedInput: 200, Output: 20}
	ledgerRun(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: parent, Attempt: 1, Stage: "review", Usage: usage, Result: `{"prior":[{"finding":1,"resolved":true},{"finding":2,"resolved":false}]}`, StartedAt: ledgerAt(200), FinishedAt: ledgerAt(900)})
	want[0].Review, want[0].CauseFixed, want[0].CauseUnresolved = usage, 2, 1
	ledgerEqual(t, ledgerRead(t, s, ledgerAt(0), ledgerAt(600)), want)
}

func checkGradeSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grade.sqlite3")
	s := runsStoreWithDefinition(t, path, "native", strings.Replace(schema, ",'grade'", "", 1))
	ref := addTasks(t, s)
	before, events := seedOldRuns(t, s, ref, "native")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	assertRunsRebuilt(t, s, ref, before, events)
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
			retroTaskRow(t, s, "g", "work", status, 1, `[]`)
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
				r.GoalID, r.TaskID, r.StartedAt = "g", "work", ledgerAt(i*60)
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
	retroTaskRow(t, s, "g", "work", "blocked", 1, `[]`)
	if _, err := s.db.Exec("UPDATE tasks SET attempt=1"); err != nil {
		t.Fatal(err)
	}
	ledgerRun(t, s, Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "implement", Status: "failed", Failure: graph.Failure("needs_input")})
	rows := ledgerRead(t, s, ledgerAt(0), ledgerAt(600))
	if len(rows) != 1 || !rows[0].Finished || rows[0].Questions != 1 || rows[0].Outcome != "needs_input" {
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
	res, err := s.db.Exec(`INSERT INTO runs(goal_id,task_id,stage,attempt,round,status,failure,started_at,finished_at,base_commit,candidate_commit,result,input_tokens,output_tokens,cached_input_tokens,parent_run) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,NULLIF(?,0))`, r.GoalID, r.TaskID, r.Stage, r.Attempt, r.Round, r.Status, string(r.Failure), timestamp(r.StartedAt), finished, r.BaseCommit, r.CandidateCommit, r.Result, r.Usage.Input, r.Usage.Output, r.Usage.CachedInput, r.ParentRun)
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

func retroTaskRow(t *testing.T, s *Store, goal, id, status string, seq int, touches string) {
	if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, goal, goal, "spec", timestamp(retroAt(-3000))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,seq,created_at,updated_at,touches) VALUES(?,?,?,?,?,?,?,?,?)`, goal, id, id, "spec", status, seq+100, timestamp(retroAt(0)), timestamp(retroAt(0)), touches); err != nil {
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
