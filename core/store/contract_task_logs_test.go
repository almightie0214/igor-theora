package store

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"

	"reflect"
	"testing"
	"time"
)

func TestTaskLogs(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"TaskLogSnapshotAcrossRuns", checkTaskLogSnapshotAcrossRuns},
		{"TaskLogFiltersAndEmptyHeaders", checkTaskLogFiltersAndEmptyHeaders},
		{"LatestTaskLogSnapshot", checkLatestTaskLogSnapshot},
		{"ToolOutputTaskScope", checkToolOutputTaskScope},
		{"HistoricalCoordination", checkTaskLogCoordination},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkTaskLogSnapshotAcrossRuns(t *testing.T) {
	reader, writer, ref, a, b := newTaskLogPair(t)
	ctx := context.Background()
	// Open the TaskLog statement's snapshot before another connection commits; no scheduler race.
	rows, err := reader.db.QueryContext(ctx, taskLogQuery, 0, ref.GoalID, ref.ID, 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("missing first run", rows.Err())
	}
	run, event, err := scanTaskLogRow(rows)
	if err != nil || run.ID != a || event == nil {
		t.Fatalf("first row: %+v %+v %v", run, event, err)
	}
	if event.Seq != 1 {
		t.Fatal(event)
	}
	newRun := appendTaskLogDuringRead(t, writer, ref, a, b)
	remaining, err := readTaskLog(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(taskLogRunIDs(remaining), []int64{b}) || remaining[0].Run.Status != "running" {
		t.Fatalf("mixed run snapshot: %+v", remaining)
	}
	if got := taskLogSequences(remaining); !reflect.DeepEqual(got, []int64{2}) {
		t.Fatalf("mixed event snapshot: %v", got)
	}
	next, err := reader.TaskLog(ctx, ref, 0, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := taskLogSequences(next); !reflect.DeepEqual(got, []int64{3, 4, 5}) {
		t.Fatalf("after cursor lost events: %v", got)
	}
	if !reflect.DeepEqual(taskLogRunIDs(next), []int64{a, b, newRun}) {
		t.Fatalf("new run missing: %+v", next)
	}
}

func checkTaskLogFiltersAndEmptyHeaders(t *testing.T) {
	reader, writer, ref, a, b := newTaskLogPair(t)
	newRun := appendTaskLogDuringRead(t, writer, ref, a, b)
	for _, tc := range []struct {
		attempt    int
		run, after int64
		ids, seqs  []int64
	}{
		{0, 0, 0, []int64{a, b, newRun}, []int64{1, 3, 2, 4, 5}},
		{1, 0, 2, []int64{a, b}, []int64{3, 4}},
		{2, 0, 0, []int64{newRun}, []int64{5}},
		{0, b, 0, []int64{b}, []int64{2, 4}},
		{2, b, 0, []int64{}, []int64{}},
		{0, 0, 5, []int64{a, b, newRun}, []int64{}},
	} {
		runs, err := reader.TaskLog(context.Background(), ref, tc.attempt, tc.run, tc.after)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(taskLogRunIDs(runs), tc.ids) || !reflect.DeepEqual(taskLogSequences(runs), tc.seqs) {
			t.Fatalf("%+v: %+v", tc, runs)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := reader.TaskLog(ctx, ref, 0, 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func checkLatestTaskLogSnapshot(t *testing.T) {
	reader, writer, ref, a, b := newTaskLogPair(t)
	ctx := context.Background()
	rows, err := reader.db.QueryContext(ctx, latestTaskLogQuery, ref.GoalID, ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("missing first run", rows.Err())
	}
	run, event, err := scanTaskLogRow(rows)
	if err != nil || run.ID != a || event == nil {
		t.Fatal(run, event, err)
	}
	newRun := appendTaskLogDuringRead(t, writer, ref, a, b)
	remaining, err := readTaskLog(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(taskLogRunIDs(remaining), []int64{b}) || !reflect.DeepEqual(taskLogSequences(remaining), []int64{2}) {
		t.Fatal(remaining)
	}
	latest, err := reader.LatestTaskLog(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(taskLogRunIDs(latest), []int64{newRun}) || !reflect.DeepEqual(taskLogSequences(latest), []int64{5}) {
		t.Fatal(latest)
	}
}

func checkToolOutputTaskScope(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	if err := s.AddGoal(ctx, graph.Goal{ID: "other", Title: "other", Spec: "spec"}, []graph.Task{{GoalID: "other", ID: "a", Title: "a", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goal, task, kind, call, output string
		attempt, round                 int
	}{
		{"g", "a", "tool_result", "old", "original\n글\n[truncated 100 bytes]", 1, 1},
		{"g", "a", "tool_result", "new", "", 2, 2},
		{"g", "b", "tool_result", "old", "another task", 1, 1},
		{"other", "a", "tool_result", "old", "another goal", 1, 1},
		{"g", "a", "note", "old", "not a tool result", 2, 2},
		{"g", "a", "tool_result", "duplicate", "first", 1, 1},
		{"g", "a", "tool_result", "duplicate", "latest", 2, 2},
	} {
		id, err := s.StartRun(ctx, Run{GoalID: tc.goal, TaskID: tc.task, Attempt: tc.attempt, Round: tc.round, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(map[string]string{"type": "function_call_output", "call_id": tc.call, "output": tc.output})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, tc.kind, string(payload), at); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "interrupted", graph.Interrupted, "null", Usage{}, at.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	for call, want := range map[string]string{"old": "original\n글\n[truncated 100 bytes]", "new": "", "duplicate": "latest"} {
		if got, err := s.ToolOutput(ctx, ref, call); err != nil || got != want {
			t.Fatalf("call=%s output=%q error=%v; want %q", call, got, err, want)
		}
	}
	for _, call := range []string{"", "missing", `old" OR 1=1 --`} {
		if _, err := s.ToolOutput(ctx, ref, call); err == nil {
			t.Fatalf("accepted call %q", call)
		}
	}
	if _, err := s.ToolOutput(ctx, graph.TaskRef{GoalID: "g", ID: "absent"}, "old"); err == nil {
		t.Fatal("accepted call from absent Task")
	}
}

func checkTaskLogCoordination(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	active, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "implement", Attempt: 1, StartedAt: designAt()})
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: designAt()})
	if err != nil {
		t.Fatal(err)
	}
	const payload = `{"operator_message":{"by":"maestro","text":"raw direction"}}`
	if err := s.AppendEvent(ctx, old, "note", payload, designAt()); err != nil {
		t.Fatal(err)
	}
	logs, err := s.TaskLog(ctx, ref, 0, old, 0)
	if err != nil || len(logs) != 1 || logs[0].Run.Stage != "maestro" || len(logs[0].Events) != 1 || logs[0].Events[0].Payload != payload {
		t.Fatal("historical stage or by lost", logs, err)
	}
	latest, err := s.LatestTaskRuns(ctx)
	if err != nil || len(latest) != 1 || latest[0].ID != active {
		t.Fatal("historical stage replaced active run", latest, err)
	}
	logs, err = s.LatestTaskLog(ctx, ref)
	if err != nil || len(logs) != 1 || logs[0].Run.ID != active {
		t.Fatal("historical attempt replaced latest log", logs, err)
	}
}

func taskLogSequences(runs []TaskLogRun) []int64 {
	seqs := []int64{}
	for _, run := range runs {
		for _, event := range run.Events {
			seqs = append(seqs, event.Seq)
		}
	}
	return seqs
}

func taskLogRunIDs(runs []TaskLogRun) []int64 {
	ids := []int64{}
	for _, run := range runs {
		ids = append(ids, run.Run.ID)
	}
	return ids
}

func appendTaskLogDuringRead(t *testing.T, s *Store, ref graph.TaskRef, a, b int64) int64 {
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC)
	for _, id := range []int64{a, b} {
		if err := s.AppendEvent(ctx, id, "note", `{"message":"during"}`, at); err != nil {
			t.Fatal(err)
		}
	}
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"message":"new run"}`, at); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, b, "succeeded", "", `{}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	return id
}
