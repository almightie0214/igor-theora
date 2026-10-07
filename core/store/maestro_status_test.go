package store

import (
	"context"
	"testing"
	"time"
)

func TestMaestroNoticesUseLatestRunAndEventOrder(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	old := actionRun(t, s, ref, "implement", "")
	check := func(action, text string, limit bool) {
		notices, err := s.MaestroNotices(ctx, ref.GoalID)
		if err != nil {
			t.Fatal(err)
		}
		if action == "" && !limit {
			if len(notices) != 0 {
				t.Fatalf("unexpected notices: %+v", notices)
			}
			return
		}
		if len(notices) != 1 || notices[0].Task.GoalID != ref.GoalID || notices[0].Task.ID != ref.ID || notices[0].Action != action || notices[0].Text != text || notices[0].Limit != limit {
			t.Fatalf("notices: %+v", notices)
		}
	}
	check("", "", false)
	newRun := func(result string) int64 {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, "tool_call", result, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", result, Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	newRun(`{"action":"reply","text":"First line\nSecond line"}`)
	check("reply", "First line\nSecond line", false)
	// Append on an older run with an older time. Only global seq is relevant.
	if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	check("reply", "First line\nSecond line", true)
	newRun(`{"action":"answer","text":"Use text"}`)
	check("answer", "Use text", false)
	newRun(`{"action":"escalate","reason":"Human decision\nDetails"}`)
	check("escalate", "Human decision\nDetails", false)
	if notices, err := s.MaestroNotices(ctx, "missing"); err != nil || len(notices) != 0 {
		t.Fatalf("goal filter: %+v %v", notices, err)
	}
}
