package store

import (
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (t *retroTask) completion() Run {
	if !t.done {
		return Run{}
	}
	var merge, review Run
	for _, r := range t.runs {
		if r.Status != "succeeded" {
			continue
		}
		if r.Stage == "merge" && r.FinishedAt.After(merge.FinishedAt) {
			merge = r
		}
		if r.Stage == "goal_review" && r.FinishedAt.After(review.FinishedAt) {
			review = r
		}
	}
	if merge.ID != 0 {
		return merge
	}
	return review
}

func (t *retroTask) first(stage string) Run {
	var first Run
	for _, r := range t.runs {
		if stage != "" && r.Stage != stage {
			continue
		}
		if first.ID == 0 || r.StartedAt.Before(first.StartedAt) {
			first = r
		}
	}
	return first
}

func (m Metrics) taskMetrics(h retroHistory, shared []string) {
	var walls, ready, rounds []retroSample
	m.put("tasks_done", 0)
	for _, t := range h.tasks {
		if t.reserved() {
			continue
		}
		end := t.completion()
		if m.contains(end.FinishedAt) {
			first := t.first("")
			walls = append(walls, retroSample{end.FinishedAt.Sub(first.StartedAt).Hours(), []int64{first.ID, end.ID}, t})
			m.add("tasks_done", 1, end.ID)
			if sample, ok := m.reviewMetrics(t, h); ok {
				rounds = append(rounds, sample)
			}
		}
		if first := t.first("prepare"); m.contains(first.StartedAt) {
			ready = append(ready, readySample(t, first, h, shared))
		}
	}
	m.distribution("task_wall_h", walls, true)
	m.distribution("ready_wait_min", ready, true)
	m.distribution("review_rounds", rounds, false)
	for _, s := range retroTop(walls) {
		m.put("task_wall_h@"+s.task.key, s.value, s.ids...)
		m.taskCounts(s.task)
	}
	for _, s := range retroTop(ready) {
		m.put("ready_wait_min@"+s.task.key, s.value, s.ids...)
	}
}

func (m Metrics) taskCounts(t *retroTask) {
	for _, name := range []string{"implement_runs", "review_rejected", "gate_failed"} {
		m.put(name+"@"+t.key, 0)
	}
	for _, r := range t.runs {
		if r.Stage == "implement" {
			m.add("implement_runs@"+t.key, 1, r.ID)
		}
		if r.Failure == graph.ReviewRejected {
			m.add("review_rejected@"+t.key, 1, r.ID)
		}
		if r.Stage == "gate" && (r.Failure == graph.GateFailed || r.Failure == graph.MergedGateFailed) {
			m.add("gate_failed@"+t.key, 1, r.ID)
		}
	}
}

func (m Metrics) reviewMetrics(t *retroTask, h retroHistory) (retroSample, bool) {
	var round int
	var ids, raised []int64
	for _, r := range t.runs {
		if r.Stage != "review" {
			continue
		}
		ids = append(ids, r.ID)
		if r.Round > round {
			round = r.Round
		}
		for _, f := range h.results[r.ID].Findings {
			if f.Reraises != 0 {
				raised = append(raised, r.ID)
			}
		}
	}
	if round >= 2 {
		m.put("review_rounds@"+t.key, float64(round), ids...)
	}
	if len(raised) > 0 {
		m.put("reraises@"+t.key, float64(len(raised)), raised...)
	}
	return retroSample{float64(round), ids, t}, len(ids) > 0
}

func readySample(t *retroTask, first Run, h retroHistory, shared []string) retroSample {
	ready := t.created
	for _, key := range t.deps {
		dep := h.tasks[key].completion()
		if dep.FinishedAt.After(ready) {
			ready = dep.FinishedAt
		}
	}
	sample := retroSample{value: nonnegativeMinutes(first.StartedAt, ready), task: t, ids: []int64{}}
	for _, other := range h.tasks {
		if other.key == t.key || other.reserved() || !graph.TouchesBlock(t.touches, other.touches, shared) {
			continue
		}
		for _, r := range other.runs {
			if !r.StartedAt.After(first.StartedAt) && (r.FinishedAt.IsZero() || !r.FinishedAt.Before(ready)) {
				sample.ids = append(sample.ids, r.ID)
			}
		}
	}
	return sample
}

func nonnegativeMinutes(end, start time.Time) float64 {
	if end.Before(start) {
		return 0
	}
	return end.Sub(start).Minutes()
}
