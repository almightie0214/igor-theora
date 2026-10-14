package engine

import (
	"sort"
	"time"
)

// RetroTrigger is the durable start note; manual runs never have a slot.
type RetroTrigger struct {
	Trigger string    `json:"retro_trigger"`
	Slot    time.Time `json:"slot,omitempty"`
}

type RetroRun struct {
	Started, Finished time.Time
	Status            string
	Trigger           RetroTrigger
}

// RetroDue reports admission and its next instant without mutating history.
func RetroDue(now time.Time, runs []RetroRun, every, at string, loc *time.Location) (bool, time.Time) {
	due, next, _ := retroPlan(now, runs, every, at, loc)
	return due, next
}

func retroPlan(now time.Time, runs []RetroRun, every, at string, loc *time.Location) (bool, time.Time, time.Time) {
	if every == "off" {
		return false, time.Time{}, time.Time{}
	}
	if loc == nil {
		loc = time.Local
	}
	clock, err := time.Parse("15:04", at)
	if err != nil {
		return false, time.Time{}, time.Time{}
	}
	days := map[string]int{"1d": 1, "3d": 3, "7d": 7}[every]
	if days == 0 && every != "12h" {
		return false, time.Time{}, time.Time{}
	}
	last, anchor := retroProgress(runs)
	if last != nil {
		next := last.Finished
		if next.IsZero() {
			next = last.Started
		}
		if last.Status == "failed" {
			next = next.Add(time.Hour)
		}
		return last.Status != "running" && !now.Before(next), next, last.Trigger.Slot
	}
	next := retroSlot(now, clock, every, loc)
	if !anchor.IsZero() {
		target := anchor.In(loc).AddDate(0, 0, days)
		if every == "12h" {
			target = anchor.Add(12 * time.Hour)
		}
		next = retroSlot(target, clock, every, loc)
		if next.Before(target) {
			next = retroFollowing(target, clock, every, loc)
		}
	}
	return !now.Before(next), next, retroSlot(now, clock, every, loc)
}

// retroProgress separates consumed slots from the last pending scheduled run.
func retroProgress(runs []RetroRun) (*RetroRun, time.Time) {
	history := append([]RetroRun(nil), runs...)
	sort.SliceStable(history, func(i, j int) bool { return history[i].Started.Before(history[j].Started) })
	failures := map[time.Time]int{}
	consumed := map[time.Time]bool{}
	var last *RetroRun
	var anchor time.Time
	for i := range history {
		r := &history[i]
		if r.Trigger.Trigger != "schedule" || r.Trigger.Slot.IsZero() {
			continue
		}
		slot := r.Trigger.Slot.UTC()
		last = r
		if r.Status == "failed" {
			failures[slot]++
		}
		if r.Status == "succeeded" || failures[slot] >= 2 {
			consumed[slot] = true
		}
		if consumed[slot] && slot.After(anchor) {
			anchor = slot
		}
	}
	if last != nil && consumed[last.Trigger.Slot.UTC()] {
		last = nil
	}
	return last, anchor
}

func retroGrid(t, clock time.Time, every string, loc *time.Location) []time.Time {
	t = t.In(loc)
	var grid []time.Time
	for d := -2; d <= 2; d++ {
		grid = append(grid, time.Date(t.Year(), t.Month(), t.Day()+d, clock.Hour(), clock.Minute(), 0, 0, loc))
		if every == "12h" {
			grid = append(grid, time.Date(t.Year(), t.Month(), t.Day()+d, clock.Hour()+12, clock.Minute(), 0, 0, loc))
		}
	}
	return grid
}
func retroSlot(t, clock time.Time, every string, loc *time.Location) time.Time {
	var slot time.Time
	for _, g := range retroGrid(t, clock, every, loc) {
		if !g.After(t) && g.After(slot) {
			slot = g
		}
	}
	return slot
}
func retroFollowing(t, clock time.Time, every string, loc *time.Location) time.Time {
	var next time.Time
	for _, g := range retroGrid(t, clock, every, loc) {
		if !g.Before(t) && (next.IsZero() || g.Before(next)) {
			next = g
		}
	}
	return next
}
