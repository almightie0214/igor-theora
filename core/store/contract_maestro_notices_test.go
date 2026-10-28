package store

import (
	"context"
	"reflect"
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
		{"NoticeCandidates", checkMaestroNoticeCandidates},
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
	for _, row := range []struct {
		name, result string
		limit, hide  bool
	}{
		{"omitted", `{"action":"escalate","reason":"choose"}`, true, false},
		{"human", `{"action":"escalate","reason":"choose","to":"human"}`, true, false},
		{"designer_limit", `{"action":"escalate","reason":"private","to":"designer"}`, true, true},
		{"designer", `{"action":"escalate","reason":"private","to":"designer"}`, false, true},
		{"reply", `{"action":"reply","text":"decision"}`, true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			old := actionRun(t, s, ref, "implement", "")
			id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.FinishRun(ctx, id, "succeeded", "", row.result, Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			var limitSeq int64
			var at string
			if row.limit {
				if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
					t.Fatal(err)
				}
				events, err := s.Events(ctx, old)
				if err != nil {
					t.Fatal(err)
				}
				limitSeq = events[len(events)-1].Seq
				at = events[len(events)-1].At.Format(time.RFC3339)
			}
			notices, err := s.MaestroNotices(ctx, "")
			if err != nil || len(notices) != 1 {
				t.Fatalf("notices: %+v %v", notices, err)
			}
			n := notices[0]
			want := n
			want.RunID, want.Limit, want.LimitSeq = id, row.limit, limitSeq
			if row.limit {
				want.At = at
			}
			if !reflect.DeepEqual(n, want) {
				t.Fatal(n)
			}
			human, err := s.HumanMaestroNotices(ctx, ref.GoalID)
			if err != nil || len(human) != 1 {
				t.Fatalf("human notices: %+v %v", human, err)
			}
			if row.hide {
				n.Action, n.Text, n.To = "", "", ""
			}
			if !reflect.DeepEqual(human[0], n) {
				t.Fatalf("human notice: %+v, want %+v", human[0], n)
			}
		})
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
