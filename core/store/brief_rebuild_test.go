package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStageCheckAddsLandAndCurate(t *testing.T) {
	for _, tc := range []struct {
		name, removed string
		cached        []string
		stages        []string
		goal, task    string
		attempt       int
		at            time.Time
	}{
		{"brief", ",'brief'", []string{"native", "appended", "absent"}, []string{"brief"}, BriefGoal, BriefTask, 0, time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)},
		{"watch", "", []string{"native", "appended", "absent"}, []string{"watch"}, "theora-babysitter", "babysitter", 0, time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)},
		{"release", ",'release'", []string{"native", "appended", "absent"}, []string{"release"}, "", "", 2, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"land and curate", ",'land','curate'", []string{"native"}, []string{"land", "curate", "release"}, "", "", 2, time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, cached := range tc.cached {
				t.Run(cached, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "db")
					s := runsStoreWithDefinition(t, path, cached, strings.Replace(schema, tc.removed, "", 1))
					ref := addTasks(t, s)
					before, events := seedOldRuns(t, s, ref, cached)
					var watchID int64
					if tc.name == "watch" {
						seedWatchTask(t, s)
						var err error
						watchID, err = s.StartRun(context.Background(), Run{GoalID: tc.goal, TaskID: tc.task, Stage: "watch", Round: 1, StartedAt: tc.at})
						if err != nil {
							t.Fatal(err)
						}
					}
					if err := s.Close(); err != nil {
						t.Fatal(err)
					}
					s, err := Open(path)
					if err != nil {
						t.Fatal(err)
					}
					defer s.Close()
					assertRunsRebuilt(t, s, ref, before, events)
					if watchID != 0 {
						row, err := s.LastRun(context.Background(), graph.TaskRef{GoalID: tc.goal, ID: tc.task}, "watch")
						if err != nil || row.ID != watchID || row.Stage != "watch" || row.Status != "running" {
							t.Fatal(row, err)
						}
					}
					goal, task := tc.goal, tc.task
					if goal == "" {
						goal, task = ref.GoalID, ref.ID
					}
					for _, stage := range tc.stages {
						id, err := s.StartRun(context.Background(), Run{GoalID: goal, TaskID: task, Attempt: tc.attempt, Round: 1, Stage: stage, StartedAt: tc.at})
						if err != nil || id <= 200 {
							t.Fatalf("stage %s id %d err %v", stage, id, err)
						}
					}
				})
			}
		})
	}
}
