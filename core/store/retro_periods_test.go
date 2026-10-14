package store

import (
	"context"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRetroWaitWindows(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "t", "ready", 1, `["x"]`)
	// This first episode starts before since, even though its escalation is in it.
	old := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "implement", StartedAt: retroAt(-20), FinishedAt: retroAt(-10), Status: "failed", Failure: graph.NeedsInput})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "maestro", StartedAt: retroAt(0), FinishedAt: retroAt(10), Result: `{"action":"escalate"}`})
	// Each instantaneous implement begins new work then opens a new wait.
	second := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "implement", StartedAt: retroAt(20), FinishedAt: retroAt(20), Status: "failed", Failure: graph.NeedsInput})
	escalation := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "maestro", StartedAt: retroAt(25), FinishedAt: retroAt(30), Result: `{"action":"escalate"}`})
	third := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "implement", StartedAt: retroAt(50), FinishedAt: retroAt(50), Status: "failed", Failure: graph.NeedsInput})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "prepare", StartedAt: retroAt(650)})
	// A releasing note can be attached to an older run of the same Task.
	for _, at := range []int{5, 25, 601} {
		if err := s.AppendEvent(context.Background(), old, "note", `{"operator_answer":{"by":"human"}}`, retroAt(at)); err != nil {
			t.Fatal(err)
		}
	}
	m := retroRead(t, s)
	retroValue(t, m, "human_waits", 1)
	retroValue(t, m, "human_wait_min@g/t", 30)
	retroValue(t, m, "human_wait_min.sum", 30)
	retroValue(t, m, "maestro_wait_min.sum", 550)
	retroIDs(t, m, "human_wait_min@g/t", old, second, escalation, third)
}

func TestRetroReadyWaitTop(t *testing.T) {
	s := newStore(t)
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("t%02d", i)
		retroTaskRow(t, s, "g", id, "ready", i+1, fmt.Sprintf(`["%s"]`, id))
		retroRunRow(t, s, Run{GoalID: "g", TaskID: id, Stage: "prepare", StartedAt: retroAt(60)})
		// A later prepare does not determine the window or wait duration.
		retroRunRow(t, s, Run{GoalID: "g", TaskID: id, Stage: "prepare", StartedAt: retroAt(120)})
	}
	retroTaskRow(t, s, "g", "old", "ready", 20, `["old"]`)
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "old", Stage: "prepare", StartedAt: retroAt(-1)})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "old", Stage: "prepare", StartedAt: retroAt(60)})
	retroTaskRow(t, s, "g", "early", "ready", 21, `["early"]`)
	if _, err := s.db.Exec(`UPDATE tasks SET created_at=? WHERE goal_id='g' AND id='early'`, timestamp(retroAt(20))); err != nil {
		t.Fatal(err)
	}
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "early", Stage: "prepare", StartedAt: retroAt(10)})
	m := retroRead(t, s)
	retroValue(t, m, "ready_wait_min.p50", 60)
	retroValue(t, m, "ready_wait_min.max", 60)
	count := 0
	for i := 0; i < 12; i++ {
		key := fmt.Sprintf("ready_wait_min@g/t%02d", i)
		_, ok := m.Values[key]
		if ok {
			count++
		}
		if ok != (i < 10) {
			t.Errorf("%s present=%v", key, ok)
		}
	}
	if count != 10 {
		t.Fatalf("top count: %d", count)
	}
	if _, ok := m.Values["ready_wait_min@g/old"]; ok {
		t.Fatal("selected by second prepare")
	}
	// A shorter window isolates the clamped wait, which was below the top ten.
	m, err := s.RetroMetrics(context.Background(), retroAt(0), retroAt(30), nil)
	if err != nil {
		t.Fatal(err)
	}
	retroValue(t, m, "ready_wait_min@g/early", 0)
}

func TestRetroMergeWaitBounds(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "g", "t", "done", 1, `["x"]`)
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "gate", Attempt: 1, Round: 1, CandidateCommit: "same", StartedAt: retroAt(-10), FinishedAt: retroAt(20)})
	latest := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "gate", Attempt: 1, Round: 2, CandidateCommit: "same", StartedAt: retroAt(10), FinishedAt: retroAt(21)})
	merge := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "merge", Attempt: 1, Round: 3, CandidateCommit: "same", StartedAt: retroAt(20), FinishedAt: retroAt(30)})
	m := retroRead(t, s)
	retroValue(t, m, "merge_wait_min.p50", 0)
	retroIDs(t, m, "merge_wait_min.p50", latest, merge)
}
