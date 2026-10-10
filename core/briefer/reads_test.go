package briefer

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestActionsTellWakesOnce(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	wakes := 0
	actions := Actions{Ctx: ctx, Store: s, ID: 7, Wake: func() { wakes++ }}
	if _, err := actions.Tell("g1/t1", "instruction"); !errors.Is(err, store.ErrTellNotStarted) || wakes != 0 {
		t.Fatalf("unstarted tell: %v, wakes=%d", err, wakes)
	}
	now := time.Date(2026, 10, 10, 3, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: 1, StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"전달했습니다", "이미 전달됨"} {
		text, err := actions.Tell("g1/t1", "원문 지시")
		if err != nil || text != want || wakes != 1 {
			t.Fatalf("tell %d: %q, %v, wakes=%d", i, text, err, wakes)
		}
	}
	for _, target := range []string{store.BriefGoal + "/" + store.BriefTask, "invalid", "g1/absent"} {
		if _, err := actions.Tell(target, "instruction"); err == nil || wakes != 1 {
			t.Fatalf("rejected tell %q: %v, wakes=%d", target, err, wakes)
		}
	}
	if _, err := actions.Tell("g1/t1", ""); !errors.Is(err, store.ErrTellEmpty) || wakes != 1 {
		t.Fatalf("empty tell: %v, wakes=%d", err, wakes)
	}
	checkTellMessage(t, ctx, s, id)
}

func TestTaskWaitsForOtherGoal(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	task := graph.Task{GoalID: "g2", ID: "t1", Title: "Second", Spec: "Second", Status: graph.Pending}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g2", Title: "Second", Spec: "Second"}, []graph.Task{task}, []graph.Edge{{GoalID: "g2", FromGoal: "g1", From: "t1", To: "t1"}}); err != nil {
		t.Fatal(err)
	}
	actions := Actions{Ctx: ctx, Store: s}
	for _, done := range []bool{false, true} {
		if done {
			finishSource(t, s, graph.TaskRef{GoalID: "g1", ID: "t1"})
		}
		text, err := actions.Task("g2/t1")
		if err != nil {
			t.Fatal(err)
		}
		var view struct{ Before, After, Deps []string }
		if err := json.Unmarshal([]byte(text), &view); err != nil {
			t.Fatal(err)
		}
		want := []string{"g1/t1"}
		if done {
			want = []string{}
		}
		if !reflect.DeepEqual(view.Before, []string{"g1/t1"}) || !reflect.DeepEqual(view.Deps, want) || len(view.After) != 0 {
			t.Fatalf("done=%v view=%+v", done, view)
		}
		text, err = actions.Task("g1/t1")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(text), &view); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(view.After, []string{"g2/t1"}) || len(view.Before) != 0 || len(view.Deps) != 0 {
			t.Fatalf("source: %+v", view)
		}
	}
}

func finishSource(t *testing.T, s *store.Store, ref graph.TaskRef) {
	ctx := context.Background()
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "merged"}} {
		source, err := s.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(source, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
}

func checkTellMessage(t *testing.T, ctx context.Context, s *store.Store, id int64) {
	events, err := s.OperatorMessages(ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || len(events) != 1 || events[0].RunID != id {
		t.Fatalf("operator messages: %+v, %v", events, err)
	}
	var note struct {
		Message map[string]string `json:"operator_message"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil {
		t.Fatal(err)
	}
	if note.Message["text"] != "원문 지시" || note.Message["key"] != "briefing:7" || note.Message["by"] != "human" || note.Message["via"] != "telegram" {
		t.Fatalf("operator message: %+v", note)
	}
}
