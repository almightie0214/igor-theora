package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunsRebuildAddsBriefStage(t *testing.T) {
	for _, cached := range []string{"native", "appended", "absent"} {
		t.Run(cached, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			s := runsStoreWithDefinition(t, path, cached, strings.Replace(schema, ",'brief'", "", 1))
			ref := addTasks(t, s)
			before, events := seedOldRuns(t, s, ref, cached)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			assertRunsRebuilt(t, s, ref, before, events)
			id, err := s.StartRun(context.Background(), Run{GoalID: BriefGoal, TaskID: BriefTask, Stage: "brief", Round: 1, StartedAt: time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)})
			if err != nil || id <= 200 {
				t.Fatal(id, err)
			}
		})
	}
}
