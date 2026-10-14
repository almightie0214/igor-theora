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
	for _, name := range []string{"human_waits", "human_wait_min.sum", "maestro_wait_min.sum"} {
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
			}
		}
	}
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
