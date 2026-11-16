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
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
)

func TestReviewerLessons(t *testing.T) {
	t.Parallel()
	t.Run("batches", checkReviewerBatches)
	t.Run("requests", checkReviewerLessonRequests)
	t.Run("snapshot", checkReviewerLessonSnapshot)
	t.Run("SharedReviewerLessons", checkSharedReviewerLessons)
	t.Run("embedding", func(t *testing.T) { checkLessonsEmbeddingCases(t, "reviewer") })
	for _, mode := range []string{"judge_off", "judge_error"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkReviewerLessonFallback(t, mode) }))
	}
}

func caseLessonsPickEmbedding(t *testing.T) {
	checkLessonsEmbeddingCases(t, "implementer")
}

func checkLessonsEmbeddingCases(t *testing.T, role string) {
	t.Parallel()
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("failed=%t", failed), parallelFixtureBubble(func(t *testing.T) {
			checkLessonsEmbedding(t, role, failed)
		}))
	}
}

type lessonsEmbedder struct {
	failed    bool
	documents []string
	queries   []string
}

func (j *lessonsEmbedder) Ready() bool { return true }

func (j *lessonsEmbedder) Embed(_ context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
	if query {
		j.queries = append(j.queries, texts...)
	} else {
		j.documents = append(j.documents, texts...)
	}
	if j.failed {
		return nil, []codex.RequestUsage{{Model: "lessons-model", Failed: true}}, errors.New("embedding failure")
	}
	scores := map[string]float64{"a": .6, "b": .6, "c": .6, "d": .4, "e": .3, "f": .2, "g": .1}
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		vectors[i] = []float32{1, 0}
		if !query {
			id := text[len(text)-1:]
			score := scores[id]
			vectors[i] = []float32{float32(score), float32(math.Sqrt(1 - score*score))}
		}
	}
	return vectors, []codex.RequestUsage{{Model: "lessons-model", Usage: codex.Usage{Input: 17, Known: codex.UsageKnown{Input: true}}}}, nil
}

func checkLessonsEmbedding(t *testing.T, role string, failed bool) {
	j := passingLessonJudge()
	body := pickIntro
	block := pickBlock
	prefix := "Task changes "
	if role == "reviewer" {
		body, block, prefix = reviewerIntro, reviewerBlock, "Review changes "
	}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		count := 2
		if id == "b" {
			count = 3
		}
		body += "\n\n" + block(id, count, "")
	}
	f, a := newLessonsPick(t, j, body)
	embedder := &lessonsEmbedder{failed: failed}
	f.deps.Embedder = &testRetrievalEmbedder{settings: config.Retrieval{Method: "embedding", Provider: "local", Model: "lessons-model"}, target: embedder}
	f.e = New(f.deps)
	var note lessonsNote
	if role == "reviewer" {
		f.write(".theora/lessons/reviewer/digest.md", "<!-- theora-lessons through=20 -->\n"+body)
		if err := f.e.openStage(f.ctx, a, "review"); err != nil {
			t.Fatal(err)
		}
		spec := f.e.agentSpec(f.ctx, a, "reviewer")
		note = lessonsEvent(t, f, a.runID)
		if spec.Lessons != note.Text {
			t.Fatalf("reviewer did not consume selection: %q %+v", spec.Lessons, note)
		}
	} else {
		note = prepareLessonsPick(t, f, a)
		if a.lessons != note.Text {
			t.Fatalf("implementer did not consume selection: %q %+v", a.lessons, note)
		}
	}
	given := note.Given
	if j.calls != 0 || given.Method != "embedding" || given.Input != nil || len(embedder.queries) != 1 {
		t.Fatalf("embedding routing: judge=%d queries=%v note=%+v", j.calls, embedder.queries, given)
	}
	checkLessonsEmbeddingNote(t, note, embedder, prefix, failed)
}

func checkLessonsEmbeddingNote(t *testing.T, note lessonsNote, embedder *lessonsEmbedder, prefix string, failed bool) {
	t.Helper()
	given := note.Given
	want := []string{"b", "a", "c", "d", "e"}
	selection := "ranked"
	if failed {
		want, selection = []string{"b", "a", "c", "d", "e", "f", "g"}, "judge_error"
		if given.Fallback != "embedding failure" || given.Scores != nil {
			t.Fatalf("embedding fallback: %+v", given)
		}
	} else {
		documents := []string{}
		for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			documents = append(documents, prefix+id)
		}
		if !reflect.DeepEqual(embedder.documents, documents) || len(given.Scores) != 7 || math.Abs(given.Scores["d"]-.4) > 1e-6 || math.Abs(given.Scores["g"]-.1) > 1e-6 {
			t.Fatalf("When documents=%v scores=%v", embedder.documents, given.Scores)
		}
	}
	if !reflect.DeepEqual(given.Types, want) || given.Selection != selection {
		t.Fatalf("selected=%+v want=%v selection=%s", given, want, selection)
	}
	if strings.Contains(note.Text, "## f (") != failed || strings.Contains(note.Text, "## g (") != failed {
		t.Fatalf("unselected lessons entered text: %q", note.Text)
	}
}

func caseLessonsPickByJudge(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseLessonsPickByJudge)
}

func bubblecaseLessonsPickByJudge(t *testing.T) {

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
	err = db.QueryRow(`SELECT COUNT(*),SUM(stage='lessons' AND goal_id='g1' AND task_id=? AND run_id=? AND provider='typesafe' AND model='jev-test' AND input=99),COALESCE(MAX(status),'') FROM usage WHERE kind='judge'`, a.task.ID, a.runID).Scan(&count, &correct, &recorded)
	failed := errorText != "" && errorText != "judge omitted or returned invalid answer"
	if err != nil || count != 1 || correct != 1 || (recorded == "failed") != failed {
		t.Fatalf("usage count=%d correct=%d error=%q err=%v", count, correct, recorded, err)
	}
}

func caseLessonsPickFallback(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"judge_off", "judge failure", "selection exceeded 60 seconds", "judge omitted or returned invalid answer"} {
		t.Run(reason, parallelFixtureBubble(func(t *testing.T) {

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
		}))
	}
}

func caseLessonsPickSnapshot(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseLessonsPickSnapshot)
}

func bubblecaseLessonsPickSnapshot(t *testing.T) {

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
	restarted, err := f.e.resume(f.ctx, a.task)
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
	if j != nil {
		f.deps.Judge = &judgeChoice{Judge: j, settings: config.Judge{Provider: "typesafe", Model: "jev-test"}}
	}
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
	synctest.Test(t, bubblecheckReviewerLessonRequests)
}

func bubblecheckReviewerLessonRequests(t *testing.T) {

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
	synctest.Test(t, bubblecheckReviewerLessonSnapshot)
}

func bubblecheckReviewerLessonSnapshot(t *testing.T) {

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
	if err := f.db.FinishRun(f.ctx, id, "interrupted", graph.Interrupted, "null", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

const sharedPickIntro = "# Lessons\n\nChecklist from past reviews across projects."

func sharedPickBlock(id string, count int, projects string) string {
	return pickBlock(id, count, "") + "\n- Projects: " + projects
}

func enableSharedPick(f *fixture, key string) {
	f.deps.SharedLessonsDir = filepath.Join(f.dir, ".theora", "shared-lessons")
	f.deps.ProjectKey = key
	f.e = New(f.deps)
}

func passingLessonJudge() *testJudge {
	return &testJudge{run: func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
		answers := map[string]float64{}
		for _, q := range qs {
			answers[q.ID] = .9
		}
		return answers, nil
	}}
}

func checkLessonQuestions(t *testing.T, j *testJudge, ids ...string) {
	got, want := map[string]bool{}, map[string]bool{}
	for _, q := range j.questions {
		got[q.ID] = true
	}
	for _, id := range ids {
		want[id] = true
	}
	if j.calls != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("judge calls=%d questions=%v want=%v", j.calls, got, want)
	}
}

func checkSharedNoteFields(t *testing.T, f *fixture, runID int64) {
	events, err := f.db.Events(f.ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note map[string]any
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			t.Fatal(err)
		}
		given, ok := note["lessons_given"].(map[string]any)
		if !ok {
			continue
		}
		if given["shared_digest"] != "160" || !reflect.DeepEqual(given["shared_types"], []any{"A"}) {
			t.Fatalf("shared note wire fields: %s", event.Payload)
		}
		return
	}
	t.Fatal("missing lessons_given wire note")
}

func caseSharedLessonsPick(t *testing.T) {
	t.Parallel()
	t.Run("shared_only", checkSharedPickOnly)
	t.Run("projects", checkSharedPickProjects)
	t.Run("same_name", checkSharedPickSameName)
	t.Run("fallback", checkSharedPickFallback)
	t.Run("invalid_or_absent", checkSharedPickInvalid)
	t.Run("disabled", checkSharedPickDisabled)
	t.Run("snapshot", checkSharedPickSnapshot)
}

func checkSharedPickOnly(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckSharedPickOnly) }

func bubblecheckSharedPickOnly(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		return map[string]float64{"shared/A": .9, "shared/B": .2}, nil
	}}
	f.deps.Judge = j
	enableSharedPick(f, "project:c")
	f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=160 -->\n"+sharedPickIntro+"\n\n"+sharedPickBlock("A", 10, "project:a")+"\n\n"+sharedPickBlock("B", 20, "project:b"))
	f.done()
	f.waitJobs()
	note := lessonsEvent(t, f, runsAt(f.runs("t1"), "prepare")[0].ID)
	want := sharedPickIntro + "\n\n" + pickBlock("A", 10, "")
	if note.Text != want || note.Given.SharedDigest != "160" || !reflect.DeepEqual(note.Given.SharedTypes, []string{"A"}) || !reflect.DeepEqual(note.Given.Types, []string{"shared/A"}) {
		t.Fatalf("shared-only note: %+v text=%q", note.Given, note.Text)
	}
	checkLessonQuestions(t, j, "shared/A", "shared/B")
	checkSharedNoteFields(t, f, runsAt(f.runs("t1"), "prepare")[0].ID)
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	seen := false
	for _, req := range f.provider.requests {
		if req.Model == "implementer" {
			seen = true
			if !strings.HasSuffix(req.Instructions, "\n\n"+want) {
				t.Fatalf("provider instructions do not end with selected shared lessons: %q", req.Instructions)
			}
		}
	}
	if !seen {
		t.Fatal("no implementer request")
	}
}

func checkSharedPickProjects(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		key string
		ids []string
	}{
		{"project:a", []string{"torn_write", "shared/T2"}},
		{"project:b", []string{"torn_write", "shared/T1"}},
		{"project:c", []string{"torn_write", "shared/T1", "shared/T2", "shared/T3"}},
	} {
		t.Run(row.key, parallelFixtureBubble(func(t *testing.T) {

			j := passingLessonJudge()
			f, a := newLessonsPick(t, j, pickIntro+"\n\n"+pickBlock("torn_write", 1, ""))
			enableSharedPick(f, row.key)
			f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=160 -->\n"+sharedPickIntro+"\n\n"+sharedPickBlock("T1", 1, "project:a")+"\n\n"+sharedPickBlock("T2", 1, "project:b")+"\n\n"+sharedPickBlock("T3", 1, "project:a, project:b"))
			note := prepareLessonsPick(t, f, a)
			checkLessonQuestions(t, j, row.ids...)
			if !strings.HasPrefix(note.Text, pickIntro) || strings.Contains(note.Text, "- Projects:") {
				t.Fatalf("wrong introduction or leaked origins: %q", note.Text)
			}
		}))
	}
}

func checkSharedPickSameName(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSharedPickSameName)
}

func bubblecheckSharedPickSameName(t *testing.T) {

	j := passingLessonJudge()
	f, a := newLessonsPick(t, j, pickIntro+"\n\n"+pickBlock("x", 1, "LOCAL_X"))
	enableSharedPick(f, "project:a")
	f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=160 -->\n"+sharedPickIntro+"\n\n"+sharedPickBlock("x", 2, "project:b"))
	note := prepareLessonsPick(t, f, a)
	checkLessonQuestions(t, j, "x", "shared/x")
	if strings.Count(note.Text, "## x (") != 2 || !strings.Contains(note.Text, "LOCAL_X") || !reflect.DeepEqual(note.Given.SharedTypes, []string{"x"}) {
		t.Fatalf("same-name types were conflated: %+v %q", note.Given, note.Text)
	}
}

func checkSharedPickFallback(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSharedPickFallback)
}

func bubblecheckSharedPickFallback(t *testing.T) {

	local := pickBlock("local", 5, strings.Repeat("가", 11000))
	shared := pickBlock("shared", 9, "")
	f, a := newLessonsPick(t, nil, pickIntro+"\n\n"+local+"\n\n"+pickBlock("tail", 1, ""))
	enableSharedPick(f, "project:a")
	f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=160 -->\n"+sharedPickIntro+"\n\n"+shared+"\n- Projects: project:b\n\n"+pickBlock("too_large", 10, strings.Repeat("나", 14000))+"\n- Projects: project:b")
	note := prepareLessonsPick(t, f, a)
	want := pickIntro + "\n\n" + shared + "\n\n" + local + "\n\n" + pickBlock("tail", 1, "")
	if note.Text != want || utf8.RuneCountInString(note.Text) > lessonsFallbackRunes || note.Given.Selection != "judge_off" || !reflect.DeepEqual(note.Given.Types, []string{"shared/shared", "local", "tail"}) || !reflect.DeepEqual(note.Given.SharedTypes, []string{"shared"}) {
		t.Fatalf("combined fallback note: %+v runes=%d", note.Given, utf8.RuneCountInString(note.Text))
	}
}

func checkSharedPickInvalid(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"invalid", "absent", "read_error"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {

			j := passingLessonJudge()
			f, a := newLessonsPick(t, j, pickIntro+"\n\n"+pickBlock("local", 1, ""))
			enableSharedPick(f, "project:a")
			if mode == "invalid" {
				f.write(".theora/shared-lessons/digest.md", "wrong through marker\n"+sharedPickIntro+"\n\n"+sharedPickBlock("bad", 1, "project:b"))
			} else if mode == "read_error" {
				f.write(".theora/shared-lessons/digest.md/child", "not a digest file")
			}
			note := prepareLessonsPick(t, f, a)
			checkLessonQuestions(t, j, "local")
			if note.Text != pickIntro+"\n\n"+pickBlock("local", 1, "") || note.Given.SharedDigest != "" || len(note.Given.SharedTypes) != 0 {
				t.Fatalf("invalid shared digest changed local selection: %+v %q", note.Given, note.Text)
			}
			log := f.log.String()
			if mode == "absent" {
				if strings.Contains(log, `"level":"WARN"`) {
					t.Fatalf("absent shared digest warned: %s", log)
				}
			} else {
				reason := "first line"
				if mode == "read_error" {
					reason = "read failed"
				}
				requireText(t, log, `"msg":"lessons skipped"`, `"level":"WARN"`, "shared digest", reason)
			}
		}))
	}
}

func checkSharedPickDisabled(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"path", "key"} {
		t.Run(field, parallelFixtureBubble(func(t *testing.T) {

			j := passingLessonJudge()
			f, a := newLessonsPick(t, j, pickIntro+"\n\n"+pickBlock("local", 1, ""))
			enableSharedPick(f, "project:a")
			f.write(".theora/shared-lessons/digest.md", "invalid digest must not be read")
			if field == "path" {
				f.deps.SharedLessonsDir = ""
			} else {
				f.deps.ProjectKey = ""
			}
			f.e = New(f.deps)
			note := prepareLessonsPick(t, f, a)
			checkLessonQuestions(t, j, "local")
			if note.Text != pickIntro+"\n\n"+pickBlock("local", 1, "") || note.Given.SharedDigest != "" || len(note.Given.SharedTypes) != 0 || strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatalf("disabled shared input read: %+v logs=%s", note, f.log.String())
			}
		}))
	}
}

func checkSharedPickSnapshot(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSharedPickSnapshot)
}

func bubblecheckSharedPickSnapshot(t *testing.T) {

	j := passingLessonJudge()
	f, a := newLessonsPick(t, j, pickIntro)
	enableSharedPick(f, "project:a")
	f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=160 -->\n"+sharedPickIntro+"\n\n"+sharedPickBlock("fixed", 1, "project:b"))
	note := prepareLessonsPick(t, f, a)
	seedLessonsRestart(t, f, a, false)
	executionSQL(t, f, `UPDATE tasks SET attempt=?,status='running',execution_selected=1 WHERE goal_id='g1' AND id='t1'`, a.task.Attempt)
	f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=180 -->\n"+sharedPickIntro+"\n\n"+sharedPickBlock("changed", 1, "project:b"))
	var delivered []string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		delivered = append(delivered, req.Instructions)
		return response(toolCall("submit", map[string]any{"summary": "done", "tests_run": []string{}})), nil
	})
	for run := 1; run <= 2; run++ {
		if err := f.e.stage(f.ctx, a, "implement", func() error {
			if err := f.e.taskPacket(f.ctx, a); err != nil {
				return err
			}
			_, err := f.e.agent(f.ctx, a, "implementer")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.e = New(f.deps)
	restarted, err := f.e.resume(f.ctx, a.task)
	if err != nil || restarted == nil || restarted.lessons != note.Text || j.calls != 1 {
		t.Fatalf("shared snapshot changed on restart: attempt=%+v calls=%d err=%v", restarted, j.calls, err)
	}
	if err := f.e.stage(f.ctx, restarted, "implement", func() error {
		_, err := f.e.agent(f.ctx, restarted, "implementer")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(delivered) != 3 || !reflect.DeepEqual(lessonsEvent(t, f, runsAt(f.runs("t1"), "prepare")[0].ID), note) {
		t.Fatalf("implement requests=%d or prepare note changed", len(delivered))
	}
	for _, instructions := range delivered {
		if !strings.HasSuffix(instructions, "\n\n"+note.Text) {
			t.Fatalf("shared snapshot changed in provider request: %q", instructions)
		}
	}
}

func caseSharedLessonsPickLag(t *testing.T) {
	t.Parallel()
	for _, folded := range []bool{false, true} {
		t.Run(fmt.Sprintf("folded=%t", folded), parallelFixtureBubble(func(t *testing.T) {

			j := passingLessonJudge()
			f, a := newLessonsPick(t, j, pickIntro+"\n\n"+pickBlock("U", 20, ""))
			enableSharedPick(f, "project:b")
			var log strings.Builder
			for i := 0; i < 180; i++ {
				key := "project:a"
				if i >= 160 {
					key = "project:b"
				}
				fmt.Fprintf(&log, "%s/L%d.0\n", key, i)
			}
			f.write(".theora/shared-lessons/log", log.String())
			through, projects := 160, "project:a"
			if folded {
				through, projects = 180, "project:a, project:b"
			}
			body := strings.Replace(sharedPickBlock("T", 160, projects), "Task changes T", "Task changes U", 1)
			if folded {
				body += "\n\n" + sharedPickBlock("V", 1, "project:b")
			}
			f.write(".theora/shared-lessons/digest.md", fmt.Sprintf("<!-- theora-lessons through=%d -->\n", through)+sharedPickIntro+"\n\n"+body)
			note := prepareLessonsPick(t, f, a)
			ids := []string{"U"}
			if !folded {
				ids = append(ids, "shared/T")
			}
			checkLessonQuestions(t, j, ids...)
			if strings.Contains(note.Text, "## T (") == folded || strings.Contains(note.Text, "## V (") || !strings.Contains(note.Text, "## U (") {
				t.Fatalf("unexpected lag selection: %q", note.Text)
			}
		}))
	}
}

func checkSharedReviewerLessons(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSharedReviewerLessons)
}

func bubblecheckSharedReviewerLessons(t *testing.T) {

	f := newFixture(t, twoReviewTasks(), nil)
	seedReviewerLessonFiles(f)
	enableSharedPick(f, "project:a")
	f.write(".theora/shared-lessons/digest.md", "<!-- theora-lessons through=160 -->\n"+sharedPickIntro+"\n\n"+sharedPickBlock("SHARED_IMPLEMENTER", 1, "project:b"))
	f.write(".theora/shared-lessons/reviewer/digest.md", "<!-- theora-lessons through=160 -->\n"+reviewerIntro+"\n\n"+reviewerBlock("SHARED_REVIEWER", 1, "")+"\n- Projects: project:b")
	f.write(".theora/shared-lessons/pairs.md", "## project:b/L1.0\n- file: t1.txt:1\nSHARED_IMPLEMENTER_PAIR\n")
	f.write(".theora/shared-lessons/log", "project:b/L1.0\n")
	f.write(".theora/shared-lessons/reviewer/pairs.md", "## project:b/D1\n- files: [\"t1.txt\"]\nSHARED_REVIEWER_PAIR\n")
	f.write(".theora/shared-lessons/reviewer/log", "project:b/D1\n")
	f.done()
	f.waitJobs()
	f.provider.mu.Lock()
	requests := append([]codex.Request(nil), f.provider.requests...)
	f.provider.mu.Unlock()
	seen := map[string]bool{}
	for _, req := range requests {
		id := packetValue(req.Items[0].Text, "ID: ")
		if req.Model != "implementer" && req.Model != "reviewer" {
			continue
		}
		seen[id+"/"+req.Model] = true
		want, reject := "SHARED_IMPLEMENTER", "SHARED_REVIEWER"
		if req.Model == "reviewer" {
			want, reject = reject, want
		}
		if !strings.Contains(req.Instructions, "## "+want+" (") || strings.Contains(req.Instructions, reject) || strings.Contains(req.Instructions, "- Projects:") || strings.Contains(req.Instructions, "SHARED_IMPLEMENTER_PAIR") || strings.Contains(req.Instructions, "SHARED_REVIEWER_PAIR") {
			t.Fatalf("shared role or file isolation failed in %s/%s: %q logs=%s", id, req.Model, req.Instructions, f.log.String())
		}
	}
	for _, id := range []string{"t1/implementer", "t1/reviewer", "t2/reviewer", "goal-review/reviewer"} {
		if !seen[id] {
			t.Fatalf("missing request %s: %v", id, seen)
		}
	}
	a := f.e.newAttempt(f.task("t1"), nil)
	for _, roleStage := range [][2]string{{"reviewer", "design_review"}, {"cause", "review"}} {
		a.stage = roleStage[1]
		if got := f.e.agentSpec(f.ctx, a, roleStage[0]).Lessons; got != "" {
			t.Fatalf("%s/%s received shared lessons: %q", roleStage[0], a.stage, got)
		}
	}
}
