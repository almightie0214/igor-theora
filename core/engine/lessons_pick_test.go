package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const pickIntro = "# Lessons\n\nChecklist from past reviews."

func pickBlock(id string, count int, padding string) string {
	return fmt.Sprintf("## %s (%d)\n- When: Task changes %s\n- Don't: mistake\n- Fix: correction%s", id, count, id, padding)
}

func newLessonsPick(t *testing.T, j Judge, body string) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=12 -->\n"+body)
	f.deps.Judge = j
	f.deps.JudgeSettings = &config.Judge{Provider: "typesafe", Model: "jev-test"}
	f.e = New(f.deps)
	task := f.task("t1")
	task.Attempt = 1
	a := f.e.newAttempt(task, nil)
	a.base = f.base
	return f, a
}

func prepareLessonsPick(t *testing.T, f *fixture, a *attemptState) lessonsNote {
	var id int64
	if err := f.e.stage(f.ctx, a, "prepare", func() error {
		id = a.runID
		a.result = map[string]string{"base_commit": a.base}
		return f.e.taskPacket(f.ctx, a)
	}); err != nil {
		t.Fatal(err)
	}
	a.runID = id // Retain the finished run id only for evidence queries below.
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		var note lessonsNote
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Given != nil {
			return note
		}
	}
	t.Fatal("prepare did not persist lessons note")
	return lessonsNote{}
}

func pickThree() string {
	return pickIntro + "\n\n" + pickBlock("a", 1, "") + "\n\n" + pickBlock("b", 9, "") + "\n\n" + pickBlock("c", 2, "")
}

func TestLessonsPickByJudge(t *testing.T) {
	t.Parallel()
	scores := map[string]float64{"a": .9, "b": .5, "c": .75}
	j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) { return scores, nil }}
	f, a := newLessonsPick(t, j, pickThree())
	note := prepareLessonsPick(t, f, a)
	want := pickIntro + "\n\n" + pickBlock("a", 1, "") + "\n\n" + pickBlock("c", 2, "")
	if a.lessons != want || note.Text != want || note.Given.Digest != "12" || !reflect.DeepEqual(note.Given.Types, []string{"a", "c"}) || !reflect.DeepEqual(note.Given.Scores, scores) || note.Given.Fallback != "" {
		t.Fatalf("lessons=%q note=%+v", a.lessons, note.Given)
	}
	if j.calls != 1 || len(j.questions) != 3 {
		t.Fatalf("judge calls=%d questions=%+v", j.calls, j.questions)
	}
	for _, q := range j.questions {
		want := codex.JudgeQuestion{ID: q.ID,
			Instructions: judgeDataInstruction + "Does this When condition apply to work the current Task must directly perform or to fixing a current finding? When: Task changes " + q.ID,
			True:         "The required implementation or verification (including explicitly required regression tests) satisfies the condition, or a current finding directly concerns this failure mode; there is a work connection beyond shared filenames or terms.",
			False:        "The condition appears only in another Task, reference, history, quotation, or an allowed-path list, or the supplied data gives no evidence it applies to the current work."}
		if q != want {
			t.Fatalf("question=%+v want=%+v", q, want)
		}
	}
	assertLessonsUsage(t, f, a, "")
}

func assertLessonsUsage(t *testing.T, f *fixture, a *attemptState, errorText string) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count, correct int
	var recorded string
	err = db.QueryRow(`SELECT COUNT(*),SUM(purpose='lessons' AND goal_id='g1' AND task_id=? AND run_id=? AND model='jev-test' AND requests=1 AND input_tokens=99),group_concat(error) FROM judge_usage`, a.task.ID, a.runID).Scan(&count, &correct, &recorded)
	if err != nil || count != 1 || correct != 1 || recorded != errorText {
		t.Fatalf("usage count=%d correct=%d error=%q err=%v", count, correct, recorded, err)
	}
}

func TestLessonsPickFallback(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"judge_off", "judge failure", "selection exceeded 60 seconds", "judge omitted or returned invalid answer"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			j := &testJudge{}
			var judge Judge = j
			if reason == "judge_off" {
				judge = nil
			}
			large := pickBlock("b", 9, strings.Repeat("가", 14000))
			first := pickBlock("a", 5, strings.Repeat("나", 11000))
			last := pickBlock("c", 2, "")
			f, a := newLessonsPick(t, judge, pickIntro+"\n\n"+last+"\n\n"+large+"\n\n"+first)
			j.run = func(ctx context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
				switch reason {
				case "selection exceeded 60 seconds":
					f.clock.advance(60 * time.Second)
					<-ctx.Done()
					return nil, ctx.Err()
				case "judge omitted or returned invalid answer":
					return map[string]float64{"a": .9}, nil
				default:
					return nil, errors.New(reason)
				}
			}
			note := prepareLessonsPick(t, f, a)
			want := pickIntro + "\n\n" + first + "\n\n" + last
			if a.lessons != want || utf8.RuneCountInString(a.lessons) > lessonsFallbackRunes || !reflect.DeepEqual(note.Given.Types, []string{"a", "c"}) || note.Given.Fallback != reason || note.Given.Scores != nil {
				t.Fatalf("body runes=%d note=%+v", utf8.RuneCountInString(a.lessons), note.Given)
			}
			log := f.log.String()
			if strings.Count(log, `"msg":"lessons judge skipped"`) != 1 || !strings.Contains(log, `"level":"WARN"`) || !strings.Contains(log, `"task":"g1/t1"`) || !strings.Contains(log, fmt.Sprintf(`"run":%d`, a.runID)) || !strings.Contains(log, `"reason":"`+reason+`"`) {
				t.Fatalf("fallback WARN: %s", log)
			}
			if judge != nil {
				assertLessonsUsage(t, f, a, reason)
			} else if totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now()); err != nil || totals.All != (store.JudgeTotal{}) {
				t.Fatalf("disabled judge usage: %+v %v", totals, err)
			}
		})
	}
}

func TestLessonsPickLongIntro(t *testing.T) {
	t.Parallel()
	intro := strings.Repeat("가", 12001)
	f, a := newLessonsPick(t, nil, intro+"\n\n"+pickBlock("a", 9, ""))
	note := prepareLessonsPick(t, f, a)
	if a.lessons != strings.Repeat("가", lessonsFallbackRunes) || len(note.Given.Types) != 0 || note.Given.Fallback != "judge_off" {
		t.Fatalf("intro truncation: runes=%d note=%+v", utf8.RuneCountInString(a.lessons), note.Given)
	}
}

func TestLessonsPickUsesTaskText(t *testing.T) {
	t.Parallel()
	j := &testJudge{}
	f, _ := newLessonsPick(t, j, pickThree())
	goal := graph.Goal{ID: "g2", Title: "Long Goal", Spec: strings.Repeat("GOAL SPEC MUST NOT BE SENT", 1000)}
	tasks := []graph.Task{
		{GoalID: "g2", ID: "alpha", Title: "Alpha", Status: graph.Pending, Spec: "Change alpha. " + strings.Repeat("가", 7000)},
		{GoalID: "g2", ID: "beta", Title: "Beta", Status: graph.Pending, Spec: "Change beta. " + strings.Repeat("나", 7000)},
	}
	if err := f.db.AddGoal(f.ctx, goal, tasks, nil); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		task.Attempt = 1
		a := f.e.newAttempt(task, nil)
		a.base = f.base
		prepareLessonsPick(t, f, a)
		if len([]rune(j.state)) != 6000 || !strings.Contains(j.state, "Task id: "+task.ID) || !strings.Contains(j.state, "Task title: "+task.Title) || !strings.Contains(j.state, "Goal title: Long Goal") || !strings.Contains(j.state, "# Work\nChange "+task.ID+".") || !strings.HasSuffix(j.state, "[truncated]") || strings.Contains(j.state, "GOAL SPEC") || a.packet.GoalSpec != goal.Spec {
			t.Fatalf("judge state=%q", j.state)
		}
	}
	if j.calls != 2 {
		t.Fatalf("judge calls=%d", j.calls)
	}
}

func TestLessonsPickOutsidePrepare(t *testing.T) {
	t.Parallel()
	j := &testJudge{}
	f, a := newLessonsPick(t, j, pickThree())
	seedLessonsRestart(t, f, a, true)
	f.e = New(f.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || restarted == nil {
		t.Fatalf("restart: %v", err)
	}
	want := pickIntro + "\n\n" + pickBlock("b", 9, "") + "\n\n" + pickBlock("c", 2, "") + "\n\n" + pickBlock("a", 1, "")
	if j.calls != 0 || restarted.lessons != want || !strings.Contains(f.log.String(), `"reason":"not_prepare"`) {
		t.Fatalf("outside prepare: calls=%d body=%q log=%s", j.calls, restarted.lessons, f.log.String())
	}
	// The old prepare stage has no open run id; it cannot send a request either.
	if err := f.e.taskPacket(f.ctx, a); err != nil || j.calls != 0 || a.lessons != want {
		t.Fatalf("prepare without run: calls=%d err=%v", j.calls, err)
	}
}

// Simulate an interrupted implement run, optionally after a prepare without a
// snapshot (its best-effort note could have been lost). No events are removed.
func seedLessonsRestart(t *testing.T, f *fixture, a *attemptState, missing bool) {
	if missing {
		if err := f.e.stage(f.ctx, a, "prepare", func() error {
			a.result = map[string]string{"base_commit": a.base}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.git.AddWorktree(f.ctx, a.worktree, a.branch, a.base); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID, Attempt: a.task.Attempt, Round: 1,
		Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestLessonsPickSnapshot(t *testing.T) {
	t.Parallel()
	j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		return map[string]float64{"a": .9, "b": .5, "c": .75}, nil
	}}
	f, a := newLessonsPick(t, j, pickThree())
	note := prepareLessonsPick(t, f, a)
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=99 -->\nChanged digest")
	f.write(".theora/lessons/after.pairs.md", "## L20.0\n- file: t1.txt\nNew pair\n")
	f.write(".theora/lessons/log", "L20.0\n")
	a.round, a.stage = 2, "implement"
	if err := f.e.taskPacket(f.ctx, a); err != nil || a.lessons != note.Text {
		t.Fatalf("next round changed snapshot: %q %v", a.lessons, err)
	}
	seedLessonsRestart(t, f, a, false)
	f.e = New(f.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || restarted == nil {
		t.Fatalf("restart: %v", err)
	}
	if restarted.lessons != note.Text || j.calls != 1 {
		t.Fatalf("restart changed snapshot: %q calls=%d", restarted.lessons, j.calls)
	}
}

func TestLessonsPickThresholdAndTies(t *testing.T) {
	t.Parallel()
	for _, scores := range []map[string]float64{
		{"a": .7, "b": .7, "c": .7, "d": .699},
		{"a": .1, "b": .1, "c": .1, "d": .1},
		{"a": math.NaN(), "b": .1, "c": .1, "d": .1},
	} {
		t.Run(fmt.Sprint(scores), func(t *testing.T) {
			t.Parallel()
			j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) { return scores, nil }}
			body := pickIntro + "\n\n" + pickBlock("c", 2, "") + "\n\n" + pickBlock("b", 2, "") + "\n\n" + pickBlock("a", 9, "") + "\n\n" + pickBlock("d", 1, "")
			f, a := newLessonsPick(t, j, body)
			note := prepareLessonsPick(t, f, a)
			want := []string{}
			if scores["a"] == .7 {
				want = []string{"a", "b", "c"}
			}
			if math.IsNaN(scores["a"]) {
				want = []string{"a", "b", "c", "d"}
			}
			if !reflect.DeepEqual(note.Given.Types, want) || (len(want) == 0 && a.lessons != pickIntro) {
				t.Fatalf("types=%v body=%q", note.Given.Types, a.lessons)
			}
		})
	}
}

// These tests inspect the actual call contract, not the fake's semantic quality.
func TestLessonsCriteriaDistinguishMention(t *testing.T) {
	t.Parallel()
	const when = "The Task traces dependency effects or verifies traversal behavior."
	body := pickIntro + "\n\n## traversal (1)\n- When: " + when + "\n- Don't: private mistake text\n- Fix: private correction text"
	for _, tc := range []struct {
		name, work, finding string
	}{
		{"implementation", "Trace dependency effects when an input changes.", ""},
		{"regression", "Add the explicitly required regression test for dependency traversal.", ""},
		{"finding", "Fix the current review finding.", `{"file":"t1.txt","summary":"Traversal misses a dependent","reason":"Trace dependency effects before publishing the result"}`},
		{"mention", "Edit a contract document quoting dependency traversal as history and another Task's work; do not implement traversal.", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Constant transport response: no semantic labels are scored here.
			j := &testJudge{}
			f, a := newLessonsPick(t, j, body)
			f.deps.JudgeSettings.Model = "jev-input-test"
			a.task.Spec = tc.work
			a.task.Allowed = []string{"docs/dependency-traversal.md"}
			var source int64
			if tc.finding != "" {
				source = seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[`+tc.finding+`]}`)
			}
			note := prepareLessonsPick(t, f, a)
			if j.calls != 1 || len(j.questions) != 1 {
				t.Fatalf("calls=%d questions=%+v", j.calls, j.questions)
			}
			q := j.questions[0]
			requireText(t, q.Instructions, judgeDataInstruction, "current Task must directly perform", "fixing a current finding", "When: "+when)
			requireText(t, q.True, "required implementation or verification", "explicitly required regression tests", "current finding directly concerns this failure mode", "beyond shared filenames or terms")
			requireText(t, q.False, "another Task", "reference", "history", "quotation", "allowed-path list", "no evidence it applies to the current work")
			requireText(t, j.state, "# Work\n"+tc.work, "Permitted changes (allowed)", "docs/dependency-traversal.md")
			if q.ID != "traversal" || strings.Contains(q.Instructions, "private") || q.True == "matches" || q.False == "does not match" {
				t.Fatalf("wrong question boundary: %+v", q)
			}
			checkInputNote(t, note.Given.Input, inputCall{j.state, j.questions}, a.base)
			if source != 0 {
				requireText(t, j.state, "# Current findings", "Traversal misses a dependent", "Trace dependency effects before publishing the result")
				if note.Given.Input.Source == nil || note.Given.Input.Source.Run != source {
					t.Fatalf("finding source missing: %+v", note.Given.Input)
				}
			}
		})
	}
}

func TestLessonsCriteriaKeepSelectionRules(t *testing.T) {
	t.Parallel()
	b, c := pickBlock("b", 2, ""), pickBlock("c", 2, "")
	first := pickBlock("a", 9, "")
	first += strings.Repeat("가", lessonsFallbackRunes-utf8.RuneCountInString(pickIntro+"\n\n"+first+"\n\n"+b+"\n\n"+c))
	large := pickBlock("d", 10, strings.Repeat("나", 14000))
	body := pickIntro + "\n\n" + c + "\n\n" + b + "\n\n" + large + "\n\n" + first
	pair := "## L20.0\n- file: t1.txt\nRequired pair\n\n"
	for _, mode := range []string{"ranked", "below_threshold", "judge_error", "judge_off"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			scores := map[string]float64{"a": .7, "b": .7, "c": .7, "d": .69}
			if mode == "below_threshold" {
				scores["a"], scores["b"], scores["c"] = .69, .69, .69
			}
			j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
				if mode == "judge_error" {
					return nil, errors.New("criteria transport failure")
				}
				return scores, nil
			}}
			var judge Judge = j
			if mode == "judge_off" {
				judge = nil
			}
			f, a := newLessonsPick(t, judge, body)
			f.deps.JudgeSettings.Model = "jev-input-test"
			f.write(".theora/lessons/current.pairs.md", pair+"## L21.0\n- file: unrelated.txt\nOutside touches\n")
			f.write(".theora/lessons/log", "L20.0\nL21.0\n")
			note := prepareLessonsPick(t, f, a)
			wantDigest := pickIntro + "\n\n" + first + "\n\n" + b + "\n\n" + c
			wantTypes := []string{"a", "b", "c"}
			if mode == "below_threshold" {
				wantDigest, wantTypes = pickIntro, []string{}
			}
			want := strings.TrimSpace(wantDigest + "\n\n# Lessons from the same files\n\n" + pair)
			if a.lessons != want || note.Text != want || note.Given.Digest != "12" || !reflect.DeepEqual(note.Given.Types, wantTypes) || !reflect.DeepEqual(note.Given.Pairs, []string{"L20.0"}) {
				t.Fatalf("selection changed: types=%v pairs=%v digest=%s runes=%d", note.Given.Types, note.Given.Pairs, note.Given.Digest, utf8.RuneCountInString(note.Text))
			}
			if (mode == "judge_error" || mode == "judge_off") && (utf8.RuneCountInString(wantDigest) != 12000 || utf8.RuneCountInString(note.Text) <= 12000) {
				t.Fatal("fallback must stay within 12,000 runes, with a separate pair budget")
			}
			checkLessonsCriteriaRecord(t, note.Given, j, a.base, mode, scores)
		})
	}
}

func checkLessonsCriteriaRecord(t *testing.T, given *lessonsGiven, j *testJudge, base, mode string, scores map[string]float64) {
	wantFallback := ""
	switch mode {
	case "judge_off":
		wantFallback = "judge_off"
	case "judge_error":
		wantFallback = "criteria transport failure"
	}
	if given.Fallback != wantFallback {
		t.Fatalf("fallback=%q want=%q", given.Fallback, wantFallback)
	}
	if wantFallback != "" {
		if given.Scores != nil {
			t.Fatal("fallback fabricated scores")
		}
	} else if !reflect.DeepEqual(given.Scores, scores) {
		t.Fatalf("full scores lost: %v", given.Scores)
	}
	if mode == "judge_off" {
		if j.calls != 0 || given.Input != nil {
			t.Fatal("disabled judge fabricated call evidence")
		}
	} else {
		if j.calls != 1 || len(j.questions) != 4 {
			t.Fatalf("calls=%d questions=%d", j.calls, len(j.questions))
		}
		checkInputNote(t, given.Input, inputCall{j.state, j.questions}, base)
	}
}

func TestLessonsSelectionNote(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"ranked", "below_threshold", "none", "empty", "judge_off", "judge_error", "missing", "input_error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			body := pickThree()
			if mode == "none" {
				body = pickIntro
			} else if mode == "empty" {
				body = ""
			}
			j := &testJudge{}
			f, a := newLessonsPick(t, j, body)
			j.run = func(_ context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
				f.clock.advance(17 * time.Millisecond)
				scores := map[string]float64{"a": .7, "b": .69, "c": .1}
				if mode == "below_threshold" {
					scores["a"] = .69
				} else if mode == "judge_error" {
					return nil, errors.New("transport failed")
				} else if mode == "missing" {
					delete(scores, "a")
				}
				return scores, nil
			}
			if mode == "judge_off" {
				f.deps.Judge = nil
				f.e = New(f.deps)
			} else if mode == "input_error" {
				a.judgeInput = &judgeInput{err: errors.New("input lookup failed")}
			}
			given := prepareLessonsPick(t, f, a).Given
			wantReason, wantError := mode, ""
			switch mode {
			case "empty":
				wantReason = "none"
			case "judge_off":
				wantError = "judge_off"
			case "judge_error":
				wantError = "transport failed"
			case "missing":
				wantReason, wantError = "judge_error", "judge omitted or returned invalid answer"
			case "input_error":
				wantError = "input lookup failed"
			}
			if given.Selection != wantReason || given.Error != wantError {
				t.Fatalf("selection/error: %+v", given)
			}
			wantCalls := map[string]int{"ranked": 1, "below_threshold": 1, "judge_error": 1, "missing": 1}[mode]
			if j.calls != wantCalls {
				t.Fatalf("calls=%d want=%d", j.calls, wantCalls)
			}
			checkLessonMeasurements(t, f, a, given, j.calls, wantError)
			checkLessonOutcome(t, given, wantReason)
		})
	}
}

func checkLessonMeasurements(t *testing.T, f *fixture, a *attemptState, given *lessonsGiven, calls int, errorText string) {
	if calls > 0 {
		if calls != 1 || given.Requests != 1 || given.InputTokens != 99 || given.MS != 17 || given.Input == nil {
			t.Fatalf("call measurements: %+v calls=%d", given, calls)
		}
		assertLessonsUsage(t, f, a, errorText)
	} else {
		rows, err := f.db.JudgeUsageBy(f.ctx, "")
		if err != nil || len(rows) != 0 || given.Requests != 0 || given.InputTokens != 0 || given.MS != 0 || given.Input != nil {
			t.Fatalf("uncalled measurements: %+v rows=%v err=%v", given, rows, err)
		}
	}
}

func checkLessonOutcome(t *testing.T, given *lessonsGiven, reason string) {
	if reason == "ranked" && !reflect.DeepEqual(given.Types, []string{"a"}) {
		t.Fatalf("successful types: %+v", given)
	}
	if reason == "below_threshold" && (len(given.Types) != 0 || len(given.Scores) != 3 || given.Fallback != "") {
		t.Fatalf("low scores recorded as fallback or lost: %+v", given)
	}
}

func TestLessonsPickMonthlyCap(t *testing.T) {
	t.Parallel()
	j := &testJudge{}
	f, a := newLessonsPick(t, j, pickThree())
	f.deps.JudgeSettings.MonthlyUSDCap = .001
	if err := f.db.AddJudgeUsage(f.ctx, store.JudgeUsage{At: f.clock.Now(), Purpose: "lessons", GoalID: "g1", TaskID: "t1", InputTokens: 23810}); err != nil {
		t.Fatal(err)
	}
	note := prepareLessonsPick(t, f, a)
	if j.calls != 0 || note.Given.Fallback != "judge_cap" || !reflect.DeepEqual(note.Given.Types, []string{"b", "c", "a"}) {
		t.Fatalf("capped: calls=%d note=%+v", j.calls, note.Given)
	}
	if note.Given.Selection != "judge_error" || note.Given.Error != "judge_cap" || note.Given.Requests != 0 || note.Given.InputTokens != 0 || note.Given.Input != nil {
		t.Fatalf("cap admission fabricated measurements: %+v", note.Given)
	}
}
