package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func lessonFile(t *testing.T, f *fixture, name string) string {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "lessons", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReviewerPairs(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"rejected", "pass", "write-error", "busy-merge"} {
		t.Run("goal-review/"+mode, parallelFixtureBubble(func(t *testing.T) {

			checkReviewerResult(t, mode)
		}))
	}
	for _, mode := range []string{"no-design", "design", "updated", "goal-review", "write-error", "merge-lock"} {
		t.Run("defect/"+mode, parallelFixtureBubble(func(t *testing.T) {

			checkReviewerDefect(t, mode)
		}))
	}
	t.Run("invalid-files", parallelFixtureBubble(func(t *testing.T) {

		f := newFixture(t, oneTask(), nil)
		f.write(".theora/lessons/reviewer/pairs.md", "## D2\n- files: invalid\n\n")
		if _, err := lessonPairs(filepath.Join(f.e.lessonsDir(), "reviewer")); err == nil {
			t.Fatal("invalid file list accepted")
		}
	}))
}

func seedReviewerTask(f *fixture, task, from, to string) int64 {
	f.transition(task, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(task, graph.Event{Kind: graph.AttemptStarted})
	data, err := json.Marshal(agent.Review{Verdict: "pass", Summary: strings.Repeat("검", 650)})
	if err != nil {
		f.t.Fatal(err)
	}
	id := writeMissedRun(f, task, 1, "review", "succeeded", "", string(data))
	writeMissedRun(f, task, 1, "merge", "succeeded", "", fmt.Sprintf(`{"expected_old":%q,"new":%q}`, from, to))
	f.transition(task, graph.Event{Kind: graph.AttemptMerged, Commit: to})
	writeMissedRun(f, task, 2, "review", "succeeded", "", `{"verdict":"pass","summary":"Later unrelated review"}`)
	return id
}

func seedImplementerLessons(f *fixture) {
	f.write(".theora/lessons/kept.pairs.md", "## L42.0\n- task: g1/t1 attempt 1\n- file: t1.txt:1\n\n")
	f.write(".theora/lessons/log", "L42.0\n")
}

func checkImplementerLessons(t *testing.T, f *fixture) {
	if got := lessonFile(t, f, "log"); got != "L42.0\n" {
		t.Fatalf("implementer log changed: %q", got)
	}
	if got := lessonFile(t, f, "kept.pairs.md"); got != "## L42.0\n- task: g1/t1 attempt 1\n- file: t1.txt:1\n\n" {
		t.Fatalf("implementer pair changed: %q", got)
	}
	pairs, err := f.e.lessonPairs()
	if err != nil || len(pairs) != 1 || pairs["L42.0"].order != 1 {
		t.Fatalf("reviewer material leaked to implementer: %+v %v", pairs, err)
	}
}

func checkReviewerResult(t *testing.T, mode string) {
	f := newFixture(t, twoReviewTasks(), nil)
	first := f.commit(map[string]string{"t1.txt": "first\n"})
	outside := f.commit(map[string]string{"outside.txt": "not a Task\n"})
	last := f.commit(map[string]string{"t2.txt": "last\n"})
	f.moveMain(last)
	passed := seedReviewerTask(f, "t1", f.base, first)
	seedMissedTask(f, "t2", outside, last)
	seedImplementerLessons(f)
	if mode == "write-error" {
		f.write(".theora/lessons/reviewer", "not a directory")
	}
	findings := []agent.Finding{
		{Severity: "minor", File: "follow-up.txt", Summary: "Advice", Reason: "Optional"},
		{Severity: "blocking", File: "t1.txt", Line: 9, Summary: strings.Repeat("결", 320), Rule: strings.Repeat("규", 320), Reason: "Broken behavior", Trigger: "Run the first Task behavior"},
		{Severity: "blocking", File: "t2.txt", Line: 3, Summary: "No passing review", Rule: "DESIGN §14", Reason: "Broken behavior", Trigger: "Run the second Task behavior"},
		{Severity: "blocking", File: "outside.txt", Summary: "Outside", Rule: "DESIGN §14", Reason: "Not a Task merge", Trigger: "Run the unrelated behavior"},
	}
	verdict := "changes_requested"
	if mode == "pass" {
		verdict, findings = "pass", findings[:1]
	}
	review := agent.Review{Verdict: verdict, Findings: findings, Summary: "Goal verdict", Prior: []agent.PriorFinding{}}
	f.provider.set("goal-review/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("submit_review", review)), nil
	})
	if mode == "busy-merge" {
		cleaned := make(chan struct{}, 1)
		f.e.deps.Git = &reviewerCleanupGit{Git: f.git, f: f, cleaned: cleaned}
		func() {
			if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
				t.Fatal("merge lock already held")
			}
			defer f.e.unlockMerge()
			f.until(func() bool { return f.e.goalReview != nil })
			awaitSignal(t, f.waitCtx, cleaned)
		}()
	} else {
		f.until(func() bool { return f.e.goalReview != nil })
	}
	f.waitJobs()
	runs := f.runs("goal-review")
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("Goal verdict lost: %+v; %s", runs, f.log.String())
	}
	var value goalReviewResult
	if err := json.Unmarshal([]byte(runs[0].Result), &value); err != nil || value.Verdict != verdict {
		t.Fatalf("saved verdict: %+v %v", value, err)
	}
	checkImplementerLessons(t, f)
	if mode == "write-error" {
		requireText(t, f.log.String(), "WARN", "reviewer lesson recording failed")
		return
	}
	if mode == "pass" {
		if _, err := os.Stat(filepath.Join(f.e.lessonsDir(), "reviewer", "log")); !os.IsNotExist(err) {
			t.Fatalf("PASS wrote reviewer pairs: %v", err)
		}
		return
	}
	checkReviewerResultPairs(t, f, runs[0].ID, passed, review, value.Missed)
}

type reviewerCleanupGit struct {
	Git
	f       *fixture
	cleaned chan struct{}
}

func (g *reviewerCleanupGit) RemoveWorktree(ctx context.Context, path, branch string) error {
	if err := g.Git.RemoveWorktree(ctx, path, branch); err != nil {
		return err
	}
	run, err := g.f.db.LastRun(ctx, graph.TaskRef{GoalID: "g1", ID: "goal-review"}, "goal_review")
	if err == nil && run.Status == "succeeded" {
		g.cleaned <- struct{}{}
	}
	return err
}

func checkReviewerResultPairs(t *testing.T, f *fixture, run, passed int64, review agent.Review, missed []goalReviewMiss) {
	first, second := fmt.Sprintf("R%d.1", run), fmt.Sprintf("R%d.2", run)
	before := lessonFile(t, f, "reviewer/pairs.md")
	requireText(t, before, "## "+first, "- task: g1/t1", "- file: t1.txt:9", "- missed_by: "+fmt.Sprint(passed), "- finding: "+strings.Repeat("결", 300)+"\n", "- rule: "+strings.Repeat("규", 300)+"\n", "- summary: "+strings.Repeat("검", 600)+"\n", "## "+second, "- task: g1/t2", "- missed_by: 0\n- summary: \n")
	if strings.Contains(before, "Later unrelated") || strings.Contains(before, "outside.txt") {
		t.Fatal("non-source review or file included")
	}
	log := lessonFile(t, f, "reviewer/log")
	if log != first+"\n"+second+"\n" {
		t.Fatalf("wrong reviewer log: %q", log)
	}
	if len(f.e.curateDue) != 1 {
		t.Fatal("recorded pairs did not notify curator")
	}
	f.e.recordReviewLessons(f.ctx, &attemptState{task: f.task("goal-review"), runID: run}, &review, missed)
	if lessonFile(t, f, "reviewer/pairs.md") != before || lessonFile(t, f, "reviewer/log") != log {
		t.Fatal("duplicate R pair appended")
	}
	pairs, err := lessonPairs(filepath.Join(f.e.lessonsDir(), "reviewer"))
	if err != nil || !reflect.DeepEqual(selectLessons(graph.Task{Touches: []string{"T1.TXT"}}, pairs), []string{first}) || len(selectLessons(graph.Task{Touches: []string{"unrelated/"}}, pairs)) != 0 {
		t.Fatalf("R file selection: %+v %v", pairs, err)
	}
}

func checkReviewerDefect(t *testing.T, mode string) {
	f := newFixture(t, twoReviewTasks(), nil)
	changes := map[string]string{}
	want := []string{}
	for i := 21; i >= 0; i-- {
		file := fmt.Sprintf("src/file%02d.go", i)
		changes[file], want = "changed\n", append(want, file)
	}
	first := f.commit(changes)
	outside := f.commit(map[string]string{"outside.txt": "not in reviewed ranges\n"})
	last := f.commit(map[string]string{"aaa.txt": "second Task\n"})
	f.moveMain(last)
	passed := seedReviewerTask(f, "t1", f.base, first)
	seedReviewerTask(f, "t2", outside, last)
	f.done()
	clearSelection(t, f)
	seedImplementerLessons(f)
	if mode == "write-error" {
		f.write(".theora/lessons/reviewer", "not a directory")
	}
	goal := graph.Goal{ID: "defect", Title: "Defect title", Summary: "Defect summary", Spec: "Spec first paragraph.\r\nSecond line.\r\n\r\nNot the first paragraph.", DefectOf: "g1/t1"}
	if mode == "design" {
		goal.Design = "# Design\r\n\r\nPreamble not a result.\r\n\r\n## 0. 결과\r\n\r\n" + strings.Repeat("설", 650) + "\r\n\r\nNot the first paragraph."
	}
	if mode == "goal-review" {
		goal.DefectOf = "g1/goal-review"
		passed = f.runs("goal-review")[0].ID
		want = append(want, "aaa.txt")
	}
	if mode == "updated" {
		goal.DefectOf = ""
	}
	addReviewerDefect(f, goal)
	addReviewerDefect(f, graph.Goal{ID: "theora-hidden", Title: "Reserved", Spec: "Reserved", Compare: true, DefectOf: "g1/t1"})
	if mode == "merge-lock" {
		checkDefectMergeUnlock(t, f)
		return
	}
	f.tick()
	if mode == "updated" {
		if _, err := os.Stat(filepath.Join(f.e.lessonsDir(), "reviewer", "log")); !os.IsNotExist(err) {
			t.Fatalf("recorded Goal without defect_of or reserved Goal: %v", err)
		}
		if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"defect","goal":{"defect_of":"g1/t1"}}`), "human"); err != nil {
			t.Fatal(err)
		}
		f.tick()
	}
	checkImplementerLessons(t, f)
	if mode == "write-error" {
		requireText(t, f.log.String(), "WARN", "reviewer lesson recording failed")
		return
	}
	checkReviewerDefectPair(t, f, mode, passed, want)
}

func checkDefectMergeUnlock(t *testing.T, f *fixture) {
	wakes := 0
	prev := f.e.deps.AfterWake
	f.e.deps.AfterWake = func() {
		wakes++
		prev()
	}
	if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("merge lock already held")
	}
	f.tick()
	if _, err := os.Stat(filepath.Join(f.e.lessonsDir(), "reviewer", "log")); !os.IsNotExist(err) {
		t.Fatalf("recorded defect while merge lock was held: %v", err)
	}
	f.e.unlockMerge()
	wakes = 0
	f.tick()
	if wakes == 0 {
		t.Fatal("recordDefectLessons did not release through unlockMerge")
	}
	if got := lessonFile(t, f, "reviewer/log"); got == "" {
		t.Fatal("defect lesson was not recorded after unlock")
	}
	wakes = 0
	f.tick()
	if wakes != 0 {
		t.Fatalf("settled defect lesson kept waking ticks: wakes=%d", wakes)
	}
}

func addReviewerDefect(f *fixture, goal graph.Goal) {
	if err := f.db.AddGoal(f.ctx, goal, []graph.Task{{GoalID: goal.ID, ID: "fix", Title: "Fix", Spec: "Correct defect", Status: graph.Pending, Touches: []string{"src/"}}}, nil); err != nil {
		f.t.Fatal(err)
	}
}

func checkReviewerDefectPair(t *testing.T, f *fixture, mode string, passed int64, files []string) {
	goal, err := f.db.Goal(f.ctx, "defect")
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("D%d", goal.Seq)
	before := lessonFile(t, f, "reviewer/pairs.md")
	log := lessonFile(t, f, "reviewer/log")
	if log != id+"\n" {
		t.Fatalf("wrong D log: %q", log)
	}
	target := "g1/t1"
	if mode == "goal-review" {
		target = "g1/goal-review"
	}
	requireText(t, before, "## "+id, "- task: "+target, "- missed_by: "+fmt.Sprint(passed), "- title: Defect title", "- summary: Defect summary")
	paragraph := "Spec first paragraph. Second line."
	if mode == "design" {
		paragraph = strings.Repeat("설", 600)
	}
	requireText(t, before, "- defect: "+paragraph+"\n")
	if strings.Contains(before, "Not the first") || strings.Contains(before, "Preamble") || strings.Contains(before, "outside.txt") {
		t.Fatal("D includes text or files outside its source")
	}
	checkReviewerFiles(t, f, id, files)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"defect","goal":{"defect_of":"g1/t2","summary":"Changed later"}}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if lessonFile(t, f, "reviewer/pairs.md") != before || lessonFile(t, f, "reviewer/log") != log {
		t.Fatal("D pair rewritten after goal update")
	}
}

func checkReviewerFiles(t *testing.T, f *fixture, id string, files []string) {
	pairs, err := lessonPairs(filepath.Join(f.e.lessonsDir(), "reviewer"))
	want := sortedPaths(files)[:20]
	if err != nil || len(pairs) != 1 || !reflect.DeepEqual(pairs[id].files, want) {
		t.Fatalf("D changed files: %+v want %v: %v", pairs, want, err)
	}
	if !reflect.DeepEqual(selectLessons(graph.Task{Touches: []string{`SRC\`}}, pairs), []string{id}) || len(selectLessons(graph.Task{Touches: []string{"unrelated/"}}, pairs)) != 0 {
		t.Fatal("D files not used for touch selection")
	}
}
