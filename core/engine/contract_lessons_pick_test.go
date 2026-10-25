package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestReviewerLessons(t *testing.T) {
	t.Parallel()
	t.Run("batches", checkReviewerBatches)
	t.Run("requests", checkReviewerLessonRequests)
	t.Run("snapshot", checkReviewerLessonSnapshot)
	for _, mode := range []string{"judge_off", "judge_error"} {
		t.Run(mode, func(t *testing.T) { checkReviewerLessonFallback(t, mode) })
	}
}

func caseLessonsPickByJudge(t *testing.T) {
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

func caseLessonsPickFallback(t *testing.T) {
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

func caseLessonsPickSnapshot(t *testing.T) {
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
	a.runID = id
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

const reviewerIntro = "# Lessons\n\n교훈은 diff에서 볼 자리이며 판정이 아니다."

func reviewerBlock(id string, count int, padding string) string {
	return fmt.Sprintf("## %s (%d)\n- When: Review changes %s\n- Look: missed sign\n- Where: source boundary%s", id, count, id, padding)
}

func seedReviewerLessonFiles(f *fixture) {
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=12 -->\n# Lessons\nIMPLEMENTER_ONLY")
	f.write(".theora/lessons/g1.pairs.md", "## L1.0\n- file: t1.txt:1\nIMPLEMENTER_PAIR\n")
	f.write(".theora/lessons/reviewer/digest.md", "<!-- theora-lessons through=20 -->\n"+reviewerIntro)
	f.write(".theora/lessons/reviewer/pairs.md", "## D7\n- task: g1/t1\n- files: [\"t1.txt\"]\n- summary: REVIEWER_PAIR\n")
	f.write(".theora/lessons/reviewer/log", "D7\n")
}

func lessonsEvent(t *testing.T, f *fixture, id int64) lessonsNote {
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
	t.Fatalf("run %d did not persist lessons", id)
	return lessonsNote{}
}

func checkReviewerLessonRequests(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	seedReviewerLessonFiles(f)
	f.done()
	f.waitJobs()
	f.provider.mu.Lock()
	requests := append([]codex.Request(nil), f.provider.requests...)
	f.provider.mu.Unlock()
	seen := map[string]bool{}
	for _, req := range requests {
		if req.Model != "reviewer" {
			continue
		}
		id := packetValue(req.Items[0].Text, "ID: ")
		seen[id] = true
		runs := f.runs(id)
		stage := "review"
		if id == "goal-review" {
			stage = "goal_review"
		}
		run := runsAt(runs, stage)[0]
		note := lessonsEvent(t, f, run.ID)
		if !strings.HasSuffix(req.Instructions, "\n\n"+note.Text) || !strings.HasPrefix(note.Text, reviewerIntro) || note.Given.Digest != "20" {
			t.Fatalf("review instructions/note differ: %q %+v", req.Instructions, note)
		}
		if strings.Contains(req.Instructions, "IMPLEMENTER_") || strings.Contains(note.Text, "REVIEWER_PAIR") != (id != "t2") {
			t.Fatalf("cross-role or unrelated lessons entered %s: %q", id, note.Text)
		}
	}
	if len(seen) != 3 || !seen["goal-review"] || !seen["t1"] || !seen["t2"] {
		t.Fatalf("missing reviewer request: %v", seen)
	}
}

func checkReviewerLessonSnapshot(t *testing.T) {
	t.Parallel()
	j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		return map[string]float64{"a": .9, "b": .5, "c": .75}, nil
	}}
	f, a := newLessonsPick(t, j, pickThree())
	seedReviewerLessonFiles(f)
	f.write(".theora/lessons/reviewer/digest.md", "<!-- theora-lessons through=20 -->\n"+reviewerIntro+"\n\n"+reviewerBlock("a", 1, "")+"\n\n"+reviewerBlock("b", 9, "")+"\n\n"+reviewerBlock("c", 2, ""))
	var first lessonsNote
	for round := 1; round <= 2; round++ {
		a.round = round
		if err := f.e.openStage(f.ctx, a, "review"); err != nil {
			t.Fatal(err)
		}
		spec := f.e.agentSpec(f.ctx, a, "reviewer")
		note := lessonsEvent(t, f, a.runID)
		if spec.Lessons != note.Text || !reflect.DeepEqual(note.Given.Types, []string{"a", "c"}) || !reflect.DeepEqual(note.Given.Pairs, []string{"D7"}) {
			t.Fatalf("review selection = %+v, %q", note, spec.Lessons)
		}
		if round == 1 {
			first = note
		} else if !reflect.DeepEqual(note, first) {
			t.Fatalf("review snapshot changed: %+v want %+v", note, first)
		}
		if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
			t.Fatal(err)
		}
		f.write(".theora/lessons/reviewer/digest.md", "<!-- theora-lessons through=99 -->\nCHANGED")
		f.write(".theora/lessons/reviewer/pairs.md", "")
		f.e = New(f.deps)
	}
	if j.calls != 1 || first.Given.Selection != "ranked" || first.Given.Requests != 1 || first.Given.InputTokens != 99 {
		t.Fatalf("review reselected or missing usage: calls=%d %+v", j.calls, first.Given)
	}
	for _, roleStage := range [][2]string{{"reviewer", "design_review"}, {"cause", "review"}} {
		a.stage = roleStage[1]
		if got := f.e.agentSpec(f.ctx, a, roleStage[0]).Lessons; got != "" {
			t.Fatalf("%s/%s received lessons: %q", roleStage[0], a.stage, got)
		}
	}
}

func checkReviewerLessonFallback(t *testing.T, mode string) {
	t.Parallel()
	var j Judge
	if mode == "judge_error" {
		j = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
			return nil, errors.New("judge_error")
		}}
	}
	body := reviewerIntro + "\n\n" + reviewerBlock("a", 1, "") + "\n\n" + reviewerBlock("b", 9, strings.Repeat("가", 12000)) + "\n\n" + reviewerBlock("c", 2, "")
	f, a := newLessonsPick(t, j, "IMPLEMENTER_ONLY")
	f.write(".theora/lessons/reviewer/digest.md", "<!-- theora-lessons through=20 -->\n"+body)
	if err := f.e.openStage(f.ctx, a, "review"); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "reviewer")
	note := lessonsEvent(t, f, a.runID)
	if spec.Lessons != note.Text || utf8.RuneCountInString(note.Text) > lessonsFallbackRunes || !reflect.DeepEqual(note.Given.Types, []string{"c", "a"}) || note.Given.Selection != mode {
		t.Fatalf("review fallback: %+v %q", note.Given, note.Text)
	}
}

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
