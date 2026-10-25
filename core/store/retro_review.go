package store

import (
	"encoding/json"
	"fmt"
	"strings"
)

func (m Metrics) missedMetrics(h retroHistory) error {
	for _, goal := range h.goals {
		if strings.HasPrefix(goal.id, "theora-") || !m.contains(goal.created) {
			continue
		}
		var id int64
		var err error
		if task := h.tasks[goal.defect]; task != nil {
			id, err = MergedReviewRun(task.runs, task.merged)
			if err != nil {
				return err
			}
		}
		m.addMissed(goal.defect, id)
	}
	byID := make(map[int64]Run)
	for _, run := range h.runs {
		byID[run.ID] = run
		if run.Stage != "goal_review" || !m.contains(run.FinishedAt) || h.tasks[run.GoalID+"/"+run.TaskID].reserved() {
			continue
		}
		for _, miss := range h.results[run.ID].Missed {
			m.addMissed(run.GoalID+"/"+miss.Task, miss.ReviewRun)
		}
	}
	for _, task := range h.tasks {
		if !task.reserved() {
			m.lateMetrics(task, h)
		}
	}
	m.causeMetrics(h, byID)
	return nil
}

func (m Metrics) addMissed(key string, id int64) {
	if id == 0 {
		m.add("review_missed@"+key, 1)
	} else {
		m.add("review_missed@"+key, 1, id)
	}
}

// MergedReviewRun은 id 오름차순 run에서 지정 병합에 이른 독립 리뷰를 고른다.
func MergedReviewRun(runs []Run, mergedCommit string) (int64, error) {
	if mergedCommit == "" {
		return 0, nil
	}
	attempt := 0
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if attempt == 0 {
			if run.Stage != "merge" || run.Status != "succeeded" {
				continue
			}
			var result struct {
				New string `json:"new"`
			}
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return 0, fmt.Errorf("merge run %d result: %w", run.ID, err)
			}
			if result.New == mergedCommit {
				attempt = run.Attempt
			}
			continue
		}
		if run.Attempt != attempt || run.Stage == "prepare" {
			break
		}
		if run.Stage == "review" && run.Status == "succeeded" && run.ParentRun == 0 {
			return run.ID, nil
		}
	}
	return 0, nil
}

func (m Metrics) lateMetrics(t *retroTask, h retroHistory) {
	reviewed := make(map[retroGateKey]bool)
	for _, run := range t.runs {
		if run.Stage != "review" || run.ParentRun != 0 {
			continue
		}
		key := retroGateKey{run.GoalID, run.TaskID, run.Attempt, run.Round - 1}
		if run.Round >= 2 && reviewed[key] && m.contains(run.FinishedAt) {
			for _, finding := range h.results[run.ID].Findings {
				if finding.Severity == "blocking" && finding.Reraises == 0 {
					m.add("review_late@"+t.key, 1, run.ID)
				}
			}
		}
		key.round = run.Round
		reviewed[key] = true
	}
}

func (m Metrics) causeMetrics(h retroHistory, byID map[int64]Run) {
	var compared, agreed int
	var ids []int64
	for _, cause := range h.runs {
		parent := byID[cause.ParentRun]
		if cause.Stage != "review" || parent.Stage != "implement" || !m.contains(cause.StartedAt) {
			continue
		}
		task := h.tasks[parent.GoalID+"/"+parent.TaskID]
		if task.reserved() {
			continue
		}
		next := nextReview(cause, task.runs)
		prior := make(map[int]bool)
		for _, finding := range h.results[next.ID].Prior {
			prior[finding.Finding] = finding.Resolved
		}
		for _, finding := range h.results[cause.ID].Prior {
			if resolved, ok := prior[finding.Finding]; ok {
				compared++
				ids = append(ids, cause.ID)
				if resolved == finding.Resolved {
					agreed++
				}
			}
		}
	}
	if compared > 0 {
		m.put("cause_agreement", float64(agreed)/float64(compared), ids...)
	}
}

func nextReview(cause Run, runs []Run) Run {
	var next Run
	for _, run := range runs {
		if run.ParentRun != 0 || run.Stage != "prepare" && run.Stage != "review" || !retroRunBefore(cause, run) {
			continue
		}
		if next.ID == 0 || retroRunBefore(run, next) {
			next = run
		}
	}
	if next.Stage == "prepare" {
		return Run{}
	}
	return next
}

func retroRunBefore(a, b Run) bool {
	return a.StartedAt.Before(b.StartedAt) || a.StartedAt.Equal(b.StartedAt) && a.ID < b.ID
}
