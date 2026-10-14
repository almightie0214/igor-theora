package engine

import (
	"testing"
	"time"
)

func TestRetroDue(t *testing.T) {
	t.Parallel()
	loc := time.FixedZone("local", 9*3600)
	mon := time.Date(2026, 10, 12, 9, 0, 0, 0, loc)
	run := func(slot time.Time, status string, finished time.Time) RetroRun {
		return RetroRun{Started: slot.Add(90 * time.Minute), Finished: finished, Status: status, Trigger: RetroTrigger{Trigger: "schedule", Slot: slot}}
	}
	success := run(mon, "succeeded", mon.Add(2*time.Hour))
	firstFail := run(mon, "failed", mon.Add(15*time.Hour))
	secondFail := run(mon, "failed", mon.Add(17*time.Hour))
	secondFail.Started = firstFail.Finished.Add(time.Hour)
	interrupted := run(mon, "interrupted", mon.Add(16*time.Hour))
	interrupted.Started = firstFail.Finished.Add(time.Hour)
	manual := RetroRun{Started: mon.Add(18 * time.Hour), Finished: mon.Add(19 * time.Hour), Status: "succeeded", Trigger: RetroTrigger{Trigger: "now"}}
	for _, tc := range []struct {
		name, every string
		now         time.Time
		runs        []RetroRun
		due         bool
		next, slot  time.Time
	}{
		{"first", "1d", mon.Add(90 * time.Minute), nil, true, mon, mon},
		{"before first grid", "1d", mon.Add(-time.Hour), nil, true, mon.AddDate(0, 0, -1), mon.AddDate(0, 0, -1)},
		{"Monday 1030 success", "1d", mon.Add(2 * time.Hour), []RetroRun{success}, false, mon.AddDate(0, 0, 1), mon},
		{"next daily", "1d", mon.AddDate(0, 0, 1), []RetroRun{success}, true, mon.AddDate(0, 0, 1), mon.AddDate(0, 0, 1)},
		{"missed three days once", "1d", mon.AddDate(0, 0, 3).Add(time.Hour), []RetroRun{success}, true, mon.AddDate(0, 0, 1), mon.AddDate(0, 0, 3)},
		{"12h", "12h", mon.Add(13 * time.Hour), []RetroRun{success}, true, mon.Add(12 * time.Hour), mon.Add(12 * time.Hour)},
		{"3d", "3d", mon.AddDate(0, 0, 2), []RetroRun{success}, false, mon.AddDate(0, 0, 3), mon.AddDate(0, 0, 2)},
		{"7d", "7d", mon.AddDate(0, 0, 6), []RetroRun{success}, false, mon.AddDate(0, 0, 7), mon.AddDate(0, 0, 6)},
		{"failed before hour", "1d", firstFail.Finished.Add(59 * time.Minute), []RetroRun{firstFail}, false, firstFail.Finished.Add(time.Hour), mon},
		{"failed retry", "1d", firstFail.Finished.Add(time.Hour), []RetroRun{firstFail}, true, firstFail.Finished.Add(time.Hour), mon},
		{"failed across grid", "1d", mon.AddDate(0, 0, 2), []RetroRun{firstFail}, true, firstFail.Finished.Add(time.Hour), mon},
		{"two failures", "1d", secondFail.Finished, []RetroRun{firstFail, secondFail}, false, mon.AddDate(0, 0, 1), mon},
		{"two failures next", "1d", mon.AddDate(0, 0, 1), []RetroRun{firstFail, secondFail}, true, mon.AddDate(0, 0, 1), mon.AddDate(0, 0, 1)},
		{"interrupted", "1d", interrupted.Finished, []RetroRun{interrupted}, true, interrupted.Finished, mon},
		{"interrupted not failure", "1d", interrupted.Finished, []RetroRun{firstFail, interrupted}, true, interrupted.Finished, mon},
		{"manual no anchor", "1d", manual.Finished, []RetroRun{manual}, true, mon, mon},
		{"manual anchor unchanged", "1d", manual.Finished, []RetroRun{success, manual}, false, mon.AddDate(0, 0, 1), mon},
		{"manual pending unchanged", "1d", manual.Finished, []RetroRun{firstFail, manual}, true, firstFail.Finished.Add(time.Hour), mon},
	} {
		t.Run(tc.name, func(t *testing.T) {
			due, next, slot := retroPlan(tc.now, tc.runs, tc.every, "09:00", loc)
			publicDue, publicNext := RetroDue(tc.now, tc.runs, tc.every, "09:00", loc)
			if due != tc.due || !next.Equal(tc.next) || !slot.Equal(tc.slot) || due != publicDue || !next.Equal(publicNext) {
				t.Fatalf("got %v %s slot %s, want %v %s slot %s", due, next, slot, tc.due, tc.next, tc.slot)
			}
		})
	}
	if due, next := RetroDue(mon, nil, "off", "09:00", loc); due || !next.IsZero() {
		t.Fatal("off is due")
	}
	// Late at values still have both 12h grid points on every local day.
	if due, next := RetroDue(mon, nil, "12h", "21:00", loc); !due || !next.Equal(mon) {
		t.Fatalf("late at grid %v %s", due, next)
	}
}
