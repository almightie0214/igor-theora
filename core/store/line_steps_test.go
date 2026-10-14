package store

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/graph"
	"reflect"
	"testing"
	"time"
)

func lineRun(t *testing.T, s *Store, ref graph.TaskRef) int64 {
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "merge", Attempt: 1, StartedAt: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}
func lineEvent(t *testing.T, s *Store, id int64, value any) int64 {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), id, "note", string(data), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return events[len(events)-1].Seq
}
func lineValidation(t *testing.T, s *Store, id int64, commit string) int64 {
	return lineEvent(t, s, id, map[string]any{"merge_validated": map[string]any{"commit": commit, "measure": map[string]any{"core_lines": 10050, "core_package_lines": 12010, "cmd_theora_lines": 10050, "package": "core/engine"}}})
}
func TestUnpublishedLineMeasuresQuery(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ref := addTasks(t, s)
	id := lineRun(t, s, ref)
	first := lineValidation(t, s, id, "retry")
	lineEvent(t, s, id, map[string]any{"line_step": map[string]any{"commit": "retry", "validation_seq": first, "keys": map[string]any{}}})
	newer := lineValidation(t, s, id, "retry")
	lineValidation(t, s, id, "retry")
	later := lineValidation(t, s, id, "later")
	lineValidation(t, s, id, "published")
	lineEvent(t, s, id, map[string]any{"line_step": map[string]any{"commit": "published", "keys": map[string]any{"core_lines": map[string]int{"lines": 10050, "from": 10000, "to": 10000}}}})
	lineEvent(t, s, id, map[string]any{"merge_validated": map[string]string{"commit": "unmeasured"}})
	b := graph.TaskRef{GoalID: "g", ID: "b"}
	bID := lineRun(t, s, b)
	lineValidation(t, s, bID, "done")
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id='g' AND id='b'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(context.Background(), "g", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	got, err := s.UnpublishedLineMeasures(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if got[1].Commit != "later" || got[1].EventSeq != later {
		t.Fatal(got)
	}
	m := got[0]
	if m.EventSeq != newer || m.Commit != "retry" || m.Task.ID != "a" || m.Package != "core/engine" || m.Lines["core_package_lines"] != 12010 {
		t.Fatal(m)
	}
}
func TestLineStepsQuery(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ref := addTasks(t, s)
	id := lineRun(t, s, ref)
	for range 7 {
		lineEvent(t, s, id, map[string]string{"other": "note"})
	}
	task := map[string]string{"goal": "g", "id": "b"}
	seq := lineEvent(t, s, id, map[string]any{"line_step": map[string]any{"commit": "A", "package": "core/engine", "task": task, "keys": map[string]any{"core_lines": map[string]int{"lines": 15010, "from": 10000, "to": 15000}, "core_package_lines": map[string]int{"lines": 12010, "from": 10000, "to": 12000}}}})
	lineEvent(t, s, id, map[string]any{"line_step": map[string]any{"commit": "B", "task": task, "keys": map[string]any{"core_lines": map[string]int{"lines": 14900, "from": 15000, "to": 10000}}}})
	lineEvent(t, s, id, map[string]any{"line_step": map[string]any{"commit": "retired", "task": task, "validation_seq": 1, "keys": map[string]any{}}})
	got, err := s.LineSteps(context.Background())
	if err != nil || len(got) != 3 {
		t.Fatal(got, err)
	}
	b, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	want := []LineStep{
		{Key: "core_lines", Commit: "A", Package: "core/engine", Lines: 15010, From: 10000, To: 15000, EventSeq: seq},
		{Key: "core_package_lines", Commit: "A", Package: "core/engine", Lines: 12010, From: 10000, To: 12000, EventSeq: seq},
		{Key: "core_lines", Commit: "B", Lines: 14900, From: 15000, To: 10000, EventSeq: seq + 1},
	}
	for i := range want {
		want[i].Task = graph.TaskRef{GoalID: "g", ID: "b"}
		want[i].TaskSeq = b.Seq
		want[i].At = "2026-10-14T00:00:00Z"
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	active := ActiveLineSteps(got)
	if len(active) != 1 || active[0].Key != "core_package_lines" || active[0].Text() != "core/engine 12010줄 — 12000 단계를 넘음" {
		t.Fatal(active)
	}
}
