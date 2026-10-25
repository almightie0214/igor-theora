package store

import (
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type retroEpisode struct {
	start, end time.Time
	ids        []int64
	nextID     int64
}

func (m Metrics) waitMetrics(h retroHistory) {
	for _, name := range []string{
		"human_waits", "human_wait_min.sum", "maestro_wait_min.sum",
		"maestro_queue_min.sum", "maestro_run_min.sum", "maestro_after_answer_min.sum",
		"maestro_after_escalate_min.sum", "maestro_unanswered_min.sum", "maestro_after_close_min.sum",
	} {
		m.put(name, 0)
	}
	for _, t := range h.tasks {
		if t.reserved() {
			continue
		}
		for _, e := range waitEpisodes(t, h, m.Until) {
			if !m.contains(e.start) {
				continue
			}
			human := false
			for _, n := range t.notes {
				if !n.at.Before(e.start) && !n.at.After(e.end) {
					human = true
					e.ids = append(e.ids, n.id)
				}
			}
			minutes := nonnegativeMinutes(e.end, e.start)
			if human {
				m.add("human_wait_min@"+t.key, minutes, e.ids...)
				m.add("human_waits", 1, e.ids...)
				m.add("human_wait_min.sum", minutes, e.ids...)
			} else {
				m.add("maestro_wait_min.sum", minutes, e.ids...)
				m.maestroWaitMetrics(t, h, e)
			}
		}
	}
}

func (m Metrics) maestroWaitMetrics(t *retroTask, h retroHistory, e retroEpisode) {
	runs := episodeMaestroRuns(t, h, e, m.Until)
	state := "unanswered"
	if len(runs) > 0 {
		state = "queue"
	}
	for _, r := range t.runs {
		if r.ID == e.ids[0] && r.Stage == "maestro" {
			state = "after_escalate"
		}
	}
	ids := slices.Clone(e.ids)
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	add := func(name string, end, start time.Time) {
		if minutes := nonnegativeMinutes(end, start); minutes > 0 {
			m.add("maestro_"+name+"_min.sum", minutes, ids...)
		}
	}
	cursor := e.start
	for _, r := range runs {
		if r.StartedAt.After(cursor) {
			add(state, r.StartedAt, cursor)
			cursor = r.StartedAt
		}
		// Contained runs cannot change the decision belonging to the latest end.
		if !r.FinishedAt.After(cursor) {
			continue
		}
		add("run", r.FinishedAt, cursor)
		cursor = r.FinishedAt
		state = "queue"
		if r.Status == "succeeded" {
			state = "after_answer"
			switch h.results[r.ID].Action {
			case "escalate", "reply":
				state = "after_escalate"
			case "close_goal":
				state = "after_close"
			}
		}
	}
	add(state, e.end, cursor)
}

func episodeMaestroRuns(t *retroTask, h retroHistory, e retroEpisode, until time.Time) []Run {
	var runs []Run
	for _, r := range t.runs {
		if r.Stage != "maestro" || h.parents[r.ID] {
			continue
		}
		if r.FinishedAt.IsZero() {
			r.FinishedAt = until
		}
		if !r.StartedAt.Before(e.end) || !r.FinishedAt.After(e.start) {
			continue
		}
		runs = append(runs, r)
	}
	slices.SortFunc(runs, func(a, b Run) int {
		if n := a.StartedAt.Compare(b.StartedAt); n != 0 {
			return n
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	for i := range runs {
		if runs[i].StartedAt.Before(e.start) {
			runs[i].StartedAt = e.start
		}
		if runs[i].FinishedAt.After(e.end) {
			runs[i].FinishedAt = e.end
		}
	}
	return runs
}

func nextTaskRun(t *retroTask, stop Run) Run {
	var next Run
	for _, r := range t.runs {
		if r.Stage == "maestro" || r.ID <= stop.ID || r.StartedAt.Before(stop.FinishedAt) {
			continue
		}
		if next.ID == 0 || r.StartedAt.Before(next.StartedAt) {
			next = r
		}
	}
	return next
}

func waitEpisodes(t *retroTask, h retroHistory, until time.Time) []retroEpisode {
	var stops []Run
	for _, r := range t.runs {
		escalate := r.Stage == "maestro" && h.results[r.ID].Action == "escalate" && !h.parents[r.ID]
		if !r.FinishedAt.IsZero() && (r.Failure == graph.NeedsInput || escalate) {
			stops = append(stops, r)
		}
	}
	slices.SortFunc(stops, func(a, b Run) int {
		if n := a.FinishedAt.Compare(b.FinishedAt); n != 0 {
			return n
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	var episodes []retroEpisode
	for _, stop := range stops {
		if !stop.FinishedAt.Before(until) {
			continue
		}
		// A Maestro escalation during an already open wait is the same episode.
		if len(episodes) > 0 {
			last := &episodes[len(episodes)-1]
			if !stop.FinishedAt.After(last.end) && (last.nextID == 0 || stop.ID < last.nextID) {
				last.ids = append(last.ids, stop.ID)
				continue
			}
		}
		e := retroEpisode{start: stop.FinishedAt, end: until, ids: []int64{stop.ID}}
		next := nextTaskRun(t, stop)
		if next.ID != 0 && !next.StartedAt.After(until) {
			e.end = next.StartedAt
			e.nextID = next.ID
			e.ids = append(e.ids, next.ID)
		}
		episodes = append(episodes, e)
	}
	return episodes
}
