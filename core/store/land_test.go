package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStageCheckAddsLandAndCurate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	definition := strings.Replace(schema, ",'land','curate'", "", 1)
	s := runsStoreWithDefinition(t, path, "native", definition)
	ref := addTasks(t, s)
	before, events := seedOldRuns(t, s, ref, "native")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	assertRunsRebuilt(t, s, ref, before, events)
	for _, stage := range []string{"land", "curate", "release"} {
		id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: stage, StartedAt: time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)})
		if err != nil || id <= 200 {
			t.Fatalf("stage %s id %d err %v", stage, id, err)
		}
	}
}
