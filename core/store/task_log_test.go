package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func newTaskLogPair(t *testing.T) (*Store, *Store, graph.TaskRef, int64, int64) {
	path := filepath.Join(t.TempDir(), "log.sqlite3")
	reader, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	})
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	})
	ref := addTasks(t, reader)
	ids := []int64{}
	for _, stage := range []string{"implement", "maestro"} {
		id, err := writer.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: stage, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.AppendEvent(context.Background(), id, "note", `{"message":"before"}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return reader, writer, ref, ids[0], ids[1]
}

func TestTaskLogSnapshotAcrossRuns(t *testing.T) {
	reader, writer, ref, a, b := newTaskLogPair(t)
	ctx := context.Background()
	// Step the same statement used by TaskLog so the read snapshot is open
	// before another connection commits. No timing or scheduler race is needed.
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

func taskLogRunIDs(runs []TaskLogRun) []int64 {
	ids := []int64{}
	for _, run := range runs {
		ids = append(ids, run.Run.ID)
	}
	return ids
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

func TestTaskLogReadsWorktree(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := map[int64]string{}
	for _, worktree := range []string{"", ".theora/worktrees/integration", ""} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "gate", Worktree: worktree, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		want[id] = worktree
	}
	full, err := s.TaskLog(ctx, ref, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestTaskLog(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	for name, runs := range map[string][]TaskLogRun{"TaskLog": full, "LatestTaskLog": latest} {
		got := map[int64]string{}
		for _, run := range runs {
			got[run.Run.ID] = run.Run.Worktree
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s worktrees: %v, want %v", name, got, want)
		}
	}
}

func TestTaskLogReadsGateProgress(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	progress := `{"step":4,"steps":5,"command":"go test {affected}","at":"2026-01-01T00:00:00Z","packages":2,"done":1}`
	cases := []struct {
		stage, result, want string
	}{
		{"gate", `{"affected":["./one","./two"],"output":"large output","output_event":42}`, `{"affected":["./one","./two"]}`},
		{"gate", `{"affected":201,"output":"large output"}`, `{"affected":201}`},
		{"gate", `{"affected":[],"output":"large output"}`, `{"affected":[]}`},
		{"gate", `{}`, `{"affected":null}`},
		{"gate", `not JSON`, ""},
		{"gate", "", ""},
		{"implement", `{"affected":["./one"],"output":"not gate"}`, ""},
	}
	for _, tc := range cases {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: tc.stage, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetRunProgress(ctx, id, progress); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", tc.result, Usage{}, at); err != nil {
			t.Fatal(err)
		}
	}
	// An open gate starts with NULL progress and result, and has no events.
	if _, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "gate", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	full, err := s.TaskLog(ctx, ref, 0, 0, 99)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestTaskLog(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	for name, runs := range map[string][]TaskLogRun{"TaskLog": full, "LatestTaskLog": latest} {
		if len(runs) != len(cases)+1 {
			t.Fatalf("%s: got %d runs", name, len(runs))
		}
		for i, tc := range cases {
			if runs[i].Run.Progress != progress || runs[i].Run.Result != tc.want {
				t.Fatalf("%s run %d: progress=%q result=%q, want %q", name, i, runs[i].Run.Progress, runs[i].Run.Result, tc.want)
			}
		}
		if run := runs[len(cases)].Run; run.Progress != "" || run.Result != "" {
			t.Fatalf("%s open gate: %+v", name, run)
		}
	}
}

func TestTaskLogFiltersAndEmptyHeaders(t *testing.T) {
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
