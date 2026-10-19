package store

import (
	"context"
	"testing"
	"time"
)

func TestMaestroNotices(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"MaestroNoticesIncludeAnsweredQuestion", checkMaestroNoticesIncludeAnsweredQuestion},
		{"MaestroNoticeSourceIDs", checkMaestroNoticeSourceIDs},
		{"MaestroTriggerRejectsConsult", checkMaestroTriggerRejectsConsult},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkMaestroNoticesIncludeAnsweredQuestion(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ctx, ref, "Proceed\nDetails", "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"Proceed\nDetails"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	notices, err := s.MaestroNotices(ctx, ref.GoalID)
	if err != nil || len(notices) != 1 {
		t.Fatal(notices, err)
	}
	n := notices[0]
	if n.Action != "answer" || n.Text != "Proceed\nDetails" || n.RunID != id || n.Task.GoalID != ref.GoalID || n.Task.ID != ref.ID {
		t.Fatal(n)
	}
}

func checkMaestroNoticeSourceIDs(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	old := actionRun(t, s, ref, "implement", "")
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"choose"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil || len(notices) != 1 {
		t.Fatalf("notices: %+v %v", notices, err)
	}
	n := notices[0]
	if n.RunID != id || !n.Limit || n.LimitSeq != events[len(events)-1].Seq || n.At != events[len(events)-1].At.Format(time.RFC3339) {
		t.Fatal(n)
	}
}

func checkMaestroTriggerRejectsConsult(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	id := actionRun(t, s, ref, "maestro", "")
	ctx := context.Background()
	for _, kind := range []string{"consult", "unknown", ""} {
		if err := s.RecordMaestroTrigger(ctx, id, kind, 0, time.Now()); err == nil {
			t.Fatalf("accepted trigger %q", kind)
		}
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 0 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
}
