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

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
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

func lessonTouches(touches []string, file string) bool {
	file = lessonPath(file)
	for _, touch := range touches {
		touch = lessonPath(touch)
		if strings.HasPrefix(file, touch) {
			return true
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

// Called under the merge mutex only after the Goal ref has advanced. Store
// results restrict the material to this successful attempt, not prior attempts.
func (e *Engine) recordLessons(ctx context.Context, a *attemptState) {
	if err := e.appendTaskLessons(ctx, a); err != nil {
		e.deps.Logger.Warn("lesson recording failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "merge", "reason", err.Error())
	}
}

func (e *Engine) appendTaskLessons(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	source, findings, err := e.landLessonFindings(ctx, a)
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
		pairs[id] = lessonPair{text: text, file: findings[index].File, order: len(pairs) + 1}
	}
	return nil
}

func (e *Engine) landLessonFindings(ctx context.Context, a *attemptState) (int64, []agent.Finding, error) {
	if a.task.ID == "goal-review" {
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
	before := int64(1<<63 - 1)
	for {
		run, err := e.deps.Store.PriorLandRun(ctx, before, a.task.GoalID)
		if errors.Is(err, store.ErrRunNotFound) {
			return 0, nil, nil
		}
		if err != nil {
			return 0, nil, err
		}
		before = run.ID
		if run.Result == "" {
			continue
		}
		var value release.Result
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return 0, nil, err
		}
		if value.AddedTask == a.task.ID && value.Needs == "fix" {
			return run.ID, value.Findings, nil
		}
	}
}

func lessonText(id string, a *attemptState, run store.Run, finding agent.Finding, disposition agent.Disposition) string {
	line := func(text string, n int) string { return strings.Join(strings.Fields(cutRunes(text, n)), " ") }
	return fmt.Sprintf("## %s\n- task: %s/%s attempt %d\n- file: %s:%d\n- finding: %s\n- why: %s\n- fix: %s\n- fixed_in: run %d\n\n",
		id, a.task.GoalID, a.task.ID, a.task.Attempt, line(finding.File, len([]rune(finding.File))), finding.Line,
		line(finding.Summary, 300), line(finding.Reason, 1200), line(disposition.Reason, 1200), run.ID)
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
