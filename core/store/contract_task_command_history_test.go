package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskCommandHistory(t *testing.T) {
	for _, state := range []string{"undecided", "approved", "completed", "denied"} {
		t.Run(state, func(t *testing.T) { checkTaskCommandHistory(t, state) })
	}
}

func checkTaskCommandHistory(t *testing.T, state string) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref, blocking, maestro := seedTaskCommandHistory(t, s, state)
	recordUsage(t, s, maestro, Usage{Input: 17, Output: 4, CachedInput: 3}, time.Now())
	usage, err := s.Usage(ctx, ref.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.Events(ctx, blocking)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	gotRuns, err := s.Runs(ctx, ref, nil)
	if err != nil || !reflect.DeepEqual(runs, gotRuns) {
		t.Fatal("historical result or usage changed", gotRuns, err)
	}
	gotUsage, err := s.Usage(ctx, ref.GoalID)
	if err != nil || !reflect.DeepEqual(usage, gotUsage) {
		t.Fatal("historical usage changed", gotUsage, err)
	}
	after, err := s.Events(ctx, blocking)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("events changed: %v %v", after, err)
	}
}

func seedTaskCommandHistory(t *testing.T, s *Store, state string) (graph.TaskRef, int64, int64) {
	ctx := context.Background()
	ref, blocking := askedTask(t, s)
	maestro := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"approve"}`)
	payload := fmt.Sprintf(`{"run_request":{"argv":["do-not-execute"],"reason":"historic","by":"maestro","maestro_run":%d}}`, maestro)
	if err := s.AppendEvent(ctx, blocking, "note", payload, time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, blocking)
	if err != nil {
		t.Fatal(err)
	}
	seq := events[len(events)-1].Seq
	if state != "undecided" {
		approval := fmt.Sprintf(`{"run_approval":{"request":%d,"approve":%t,"by":"human"}}`, seq, state != "denied")
		if err := s.AppendEvent(ctx, blocking, "note", approval, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if state == "completed" {
		result := fmt.Sprintf(`{"run_result":{"request":%d,"exit":0,"output":"historical output"}}`, seq)
		if err := s.AppendEvent(ctx, blocking, "note", result, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return ref, blocking, maestro
}
