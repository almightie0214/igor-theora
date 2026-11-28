package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func orderedLessons(pairs map[string]lessonPair) []string {
	ids := []string{}
	for id, pair := range pairs {
		if pair.order > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return pairs[ids[i]].order > pairs[ids[j]].order })
	return ids
}

func lessonTouches(touches []string, files ...string) bool {
	for _, file := range files {
		file = lessonPath(file)
		if file == "" {
			continue
		}
		for _, touch := range touches {
			if strings.HasPrefix(file, lessonPath(touch)) {
				return true
			}
		}
	}
	return false
}

func lessonPath(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, `\`, "/"))
	clean := path.Clean(value)
	if clean == "." {
		return ""
	}
	if strings.HasSuffix(value, "/") {
		clean += "/"
	}
	return clean
}

// Under the merge mutex, only after the Goal ref has advanced, and only this successful attempt's store rows.
func (e *Engine) recordLessons(ctx context.Context, a *attemptState) {
	if err := e.appendTaskLessons(context.WithoutCancel(ctx), a); err != nil {
		e.deps.Logger.Warn("lesson recording failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "merge", "reason", err.Error())
	}
	e.shareLessons(ctx)
}

func (e *Engine) appendTaskLessons(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	source, findings, err := e.goalLessonFindings(ctx, a)
	if err != nil {
		return err
	}
	pairs, err := e.lessonPairs()
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status != "succeeded" && !(run.Stage == "review" && run.Failure == graph.ReviewRejected) {
			continue
		}
		switch run.Stage {
		case "review":
			var review agent.Review
			if err := json.Unmarshal([]byte(run.Result), &review); err != nil {
				return err
			}
			source, findings = run.ID, review.Findings
		case "implement":
			if len(findings) == 0 {
				continue
			}
			var submit agent.Submit
			if err := json.Unmarshal([]byte(run.Result), &submit); err != nil {
				return err
			}
			if err := e.appendFixedLessons(a, run, source, findings, submit.Dispositions, pairs); err != nil {
				return err
			}
			// Gate-only and conflict rounds must not consume the same findings twice.
			if len(submit.Dispositions) > 0 {
				source, findings = 0, nil
			}
		}
	}
	return nil
}

func (e *Engine) appendFixedLessons(a *attemptState, run store.Run, source int64, findings []agent.Finding, dispositions []agent.Disposition, pairs map[string]lessonPair) error {
	for _, disposition := range dispositions {
		if disposition.Action != "fixed" {
			continue
		}
		index := disposition.Finding - 1
		if index < 0 || index >= len(findings) {
			return fmt.Errorf("lesson finding index %d out of range", index)
		}
		id := fmt.Sprintf("L%d.%d", source, index)
		if pair, ok := pairs[id]; ok && pair.order > 0 {
			continue
		}
		text := lessonText(id, a, run, findings[index], disposition)
		if _, ok := pairs[id]; !ok {
			if err := appendLessonFile(filepath.Join(e.lessonsDir(), a.task.GoalID+".pairs.md"), text); err != nil {
				return err
			}
		}
		if err := appendLessonFile(filepath.Join(e.lessonsDir(), "log"), id+"\n"); err != nil {
			return err
		}
		pairs[id] = lessonPair{text: text, files: []string{findings[index].File}, order: len(pairs) + 1}
	}
	return nil
}

func (e *Engine) goalLessonFindings(ctx context.Context, a *attemptState) (int64, []agent.Finding, error) {
	if a.task.GoalReview {
		run, err := e.deps.Store.LastRun(ctx, ref(a.task), "goal_review")
		if errors.Is(err, store.ErrRunNotFound) {
			return 0, nil, nil
		}
		if err != nil {
			return 0, nil, err
		}
		var value goalReviewResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return 0, nil, err
		}
		return run.ID, value.Findings, nil
	}
	return 0, nil, nil
}

func lessonText(id string, a *attemptState, run store.Run, finding agent.Finding, disposition agent.Disposition) string {
	return fmt.Sprintf("## %s\n- task: %s/%s attempt %d\n- file: %s:%d\n- finding: %s\n- rule: %s\n- why: %s\n- fix: %s\n- fixed_in: run %d\n\n",
		id, a.task.GoalID, a.task.ID, a.task.Attempt, lessonLine(finding.File, len([]rune(finding.File))), finding.Line,
		lessonLine(finding.Summary, 300), lessonLine(finding.Rule, 300), lessonLine(disposition.Cause, 1200), lessonLine(disposition.Reason, 1200), run.ID)
}

func (e *Engine) lessonsDue() {
	select {
	case e.curateDue <- struct{}{}:
	default:
	}
	e.Wake()
}

func (e *Engine) appendReviewerLesson(id, text string, pairs map[string]lessonPair) error {
	if pairs[id].order > 0 {
		return nil
	}
	dir := filepath.Join(e.lessonsDir(), "reviewer")
	if _, found := pairs[id]; !found {
		if err := appendLessonFile(filepath.Join(dir, "pairs.md"), text); err != nil {
			return err
		}
	}
	if err := appendLessonFile(filepath.Join(dir, "log"), id+"\n"); err != nil {
		return err
	}
	pairs[id] = lessonPair{text: text, order: len(pairs) + 1}
	e.lessonsDue()
	return nil
}

func (e *Engine) recordReviewLessons(ctx context.Context, a *attemptState, review *agent.Review, missed []goalReviewMiss) {
	if len(missed) == 0 {
		return
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := e.appendReviewLessons(writeCtx, ctx, a, review.Findings, missed); err != nil {
		e.deps.Logger.Warn("reviewer lesson recording failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "goal_review", "reason", err.Error())
	}
}

func (e *Engine) appendReviewLessons(ctx, shareCtx context.Context, a *attemptState, findings []agent.Finding, missed []goalReviewMiss) error {
	texts := make([]string, 0, len(missed))
	for _, miss := range missed {
		text, err := e.reviewLessonText(ctx, a, findings[miss.Finding-1], miss)
		if err != nil {
			return err
		}
		texts = append(texts, text)
	}
	// A merge gate can hold this lock beyond the run's closing deadline; finish all store reads before waiting for it.
	if err := e.lockMerge(shareCtx, mergeLockOwner{Holder: "lessons"}); err != nil {
		return err
	}
	defer e.unlockMerge()
	defer e.shareLessons(shareCtx)
	pairs, err := lessonPairs(filepath.Join(e.lessonsDir(), "reviewer"))
	if err != nil {
		return err
	}
	for i, miss := range missed {
		id := fmt.Sprintf("R%d.%d", a.runID, miss.Finding-1)
		if err := e.appendReviewerLesson(id, texts[i], pairs); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) reviewLessonText(ctx context.Context, a *attemptState, finding agent.Finding, miss goalReviewMiss) (string, error) {
	runs, err := e.deps.Store.Runs(ctx, graph.TaskRef{GoalID: a.task.GoalID, ID: miss.Task}, nil)
	if err != nil {
		return "", err
	}
	var review agent.Review
	for _, run := range runs {
		if run.ID == miss.ReviewRun {
			if err := json.Unmarshal([]byte(run.Result), &review); err != nil {
				return "", err
			}
		}
	}
	id := fmt.Sprintf("R%d.%d", a.runID, miss.Finding-1)
	return fmt.Sprintf("## %s\n- task: %s/%s\n- file: %s:%d\n- finding: %s\n- rule: %s\n- missed_by: %d\n- summary: %s\n\n",
		id, a.task.GoalID, miss.Task, lessonLine(finding.File, len([]rune(finding.File))), finding.Line,
		lessonLine(finding.Summary, 300), lessonLine(finding.Rule, 300), miss.ReviewRun, lessonLine(review.Summary, 600)), nil
}

func (e *Engine) hasPendingDefectLessons(goals []graph.Goal) bool {
	if !e.retryReady("defect_lessons") {
		return false
	}
	for _, goal := range goals {
		if goal.DefectOf != "" && !store.ReservedGoal(goal.ID) && !goal.Compare && !e.defectRecorded[goal.Seq] {
			return true
		}
	}
	return false
}

func (e *Engine) recordDefectLessons(ctx context.Context, goals []graph.Goal) {
	if !e.hasPendingDefectLessons(goals) || !e.tryLockMerge(mergeLockOwner{Holder: "lessons"}) {
		return
	}
	defer e.unlockMerge()
	pairs, err := lessonPairs(filepath.Join(e.lessonsDir(), "reviewer"))
	if err != nil {
		e.deps.Logger.Warn("reviewer lesson recording failed", "stage", "design", "reason", err.Error())
		e.retryLater("defect_lessons")
		return
	}
	if e.defectRecorded == nil {
		e.defectRecorded = map[int]bool{}
	}
	for _, goal := range goals {
		if goal.DefectOf == "" || store.ReservedGoal(goal.ID) || goal.Compare {
			continue
		}
		if pairs[fmt.Sprintf("D%d", goal.Seq)].order > 0 {
			e.defectRecorded[goal.Seq] = true
			continue
		}
		if err := e.appendDefectLesson(ctx, goal, pairs); err != nil {
			e.deps.Logger.Warn("reviewer lesson recording failed", "goal", goal.ID, "stage", "design", "reason", err.Error())
			e.retryLater("defect_lessons")
			continue
		}
		e.defectRecorded[goal.Seq] = true
		e.shareLessons(ctx)
	}
}

func (e *Engine) appendDefectLesson(ctx context.Context, goal graph.Goal, pairs map[string]lessonPair) error {
	goal, err := e.deps.Store.Goal(ctx, goal.ID)
	if err != nil {
		return err
	}
	goalID, taskID, _ := strings.Cut(goal.DefectOf, "/")
	task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: goalID, ID: taskID})
	if err != nil {
		return err
	}
	run, files, err := e.defectLessonSource(ctx, task)
	if err != nil {
		return err
	}
	files = sortedPaths(files)
	encoded, err := json.Marshal(files[:min(20, len(files))])
	if err != nil {
		return err
	}
	id := fmt.Sprintf("D%d", goal.Seq)
	text := fmt.Sprintf("## %s\n- task: %s/%s\n- missed_by: %d\n- files: %s\n- title: %s\n- summary: %s\n- defect: %s\n\n",
		id, task.GoalID, task.ID, run, encoded, strings.Join(strings.Fields(goal.Title), " "), strings.Join(strings.Fields(goal.Summary), " "), lessonLine(defectLessonParagraph(goal), 600))
	return e.appendReviewerLesson(id, text, pairs)
}

func (e *Engine) defectLessonSource(ctx context.Context, task graph.Task) (int64, []string, error) {
	span, found, err := MergeRange(ctx, e.deps.Store, task)
	if err != nil {
		return 0, nil, err
	}
	if found {
		id, err := e.mergedReviewRun(ctx, task)
		if err != nil {
			return 0, nil, err
		}
		files, err := e.deps.Git.ChangedFiles(ctx, span.From, span.To)
		return id, files, err
	}
	run, err := e.deps.Store.LastRun(ctx, ref(task), "goal_review")
	if err != nil {
		return 0, nil, err
	}
	var review goalReviewResult
	if err := json.Unmarshal([]byte(run.Result), &review); err != nil {
		return 0, nil, err
	}
	if run.Status != "succeeded" || review.Verdict != "pass" {
		return 0, nil, fmt.Errorf("Task %s/%s has no passing Goal review", task.GoalID, task.ID)
	}
	merges, err := e.goalReviewMerges(ctx, task.GoalID)
	var files []string
	for _, merge := range merges {
		files = append(files, merge.Files...)
	}
	return run.ID, files, err
}

func defectLessonParagraph(goal graph.Goal) string {
	body := strings.ReplaceAll(goal.Spec, "\r\n", "\n")
	if goal.Design != "" {
		body = ""
		lines := strings.Split(strings.ReplaceAll(goal.Design, "\r\n", "\n"), "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "## 0.") {
				body = strings.Join(lines[i+1:], "\n")
				break
			}
		}
	}
	paragraph, _, _ := strings.Cut(strings.TrimSpace(body), "\n\n")
	return paragraph
}

func lessonLine(text string, n int) string {
	return strings.Join(strings.Fields(cutRunes(text, n)), " ")
}

func appendLessonFile(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	return errors.Join(err, file.Close())
}
