package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunsRebuildAddsReleaseStage(t *testing.T) {
	for _, cached := range []string{"native", "appended", "absent"} {
		t.Run(cached, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s := runsStoreWithDefinition(t, path, cached, strings.Replace(schema, ",'release'", "", 1))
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
			id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: "release", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
			if err != nil || id <= 200 {
				t.Fatalf("release insert / sequence: %d %v", id, err)
			}
		})
	}
}

func TestRunsRebuildStageSubset(t *testing.T) {
	for _, tc := range []struct {
		name, definition string
		changed          bool
	}{
		{"extra stage", strings.Replace(schema, "'maestro','release'", "'maestro','release','publish'", 1), false},
		{"missing review", strings.Replace(schema, ",'review'", "", 1), true},
		{"release elsewhere", strings.Replace(strings.Replace(schema, ",'release'", "", 1), "failure TEXT", "failure TEXT DEFAULT 'release'", 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s := runsStoreWithDefinition(t, path, "native", tc.definition)
			ref := addTasks(t, s)
			if _, err := s.db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq); CREATE UNIQUE INDEX IF NOT EXISTS tasks_seq ON tasks(seq)"); err != nil {
				t.Fatal(err)
			}
			// This schema-only fixture lacks the usage trigger. Create it before
			// measuring schema_version so the comparison isolates runs rebuilding.
			if err := ensureModelUsage(s.db); err != nil {
				t.Fatal(err)
			}
			var before int
			if err := s.db.QueryRow("PRAGMA schema_version").Scan(&before); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var after int
			if err := s.db.QueryRow("PRAGMA schema_version").Scan(&after); err != nil || (before != after) != tc.changed {
				t.Fatalf("schema change: %d -> %d, want changed=%v, %v", before, after, tc.changed, err)
			}
			stage := "release"
			if !tc.changed {
				stage = "publish"
			}
			actionRun(t, s, ref, stage, "")
		})
	}
}
