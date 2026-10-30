package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"

	"strings"
	"testing"
	"time"
)

func checkActionNote(t *testing.T, s *Store, runID int64, key string, want map[string]any, count int) {
	events, err := s.Events(context.Background(), runID)
	if err != nil || len(events) != count {
		t.Fatalf("notes: %+v %v, want %d", events, err, count)
	}
	var payload map[string]map[string]any
	event := events[len(events)-1]
	if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil || event.Kind != "note" {
		t.Fatalf("note schema: %+v %v", event, err)
	}
	for field, value := range want {
		if payload[key][field] != value {
			t.Fatalf("note %s: %s, want %v", field, event.Payload, value)
		}
	}
}

func askedTask(t *testing.T, s *Store) (graph.TaskRef, int64) {
	ref := seedUpdateGoal(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := actionRun(t, s, ref, "implement", graph.Failure("needs_input"))
	if _, err := s.db.Exec("UPDATE tasks SET status='blocked',blocked_reason='needs_input: Choose?' WHERE goal_id=? AND id=?", ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	return ref, id
}

func actionRun(t *testing.T, s *Store, ref graph.TaskRef, stage string, failure graph.Failure) int64 {
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	status := "succeeded"
	if failure != "" {
		status = "failed"
	}
	if failure == "needs_input" {
		if _, err := s.db.Exec("UPDATE runs SET status='failed',failure='needs_input',result='{}',finished_at=? WHERE id=?", timestamp(at), id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if err := s.FinishRun(ctx, id, status, failure, `{}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	return id
}

func goalUpdateSnapshot(t *testing.T, s *Store) string {
	var snapshot []any
	for _, table := range []string{"goals", "tasks", "task_edges", "runs", "events"} {
		rows, err := s.db.Query("SELECT * FROM " + table + " ORDER BY 1,2")
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			snapshot = append(snapshot, values)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(fmt.Errorf("snapshot: %w", err))
	}
	return string(data)
}

func seedUpdateGoal(t *testing.T, s *Store) graph.TaskRef {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(updateOriginal))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "a"}
}

const updateOriginal = `{"id":"g","title":"goal","summary":"original summary","spec":"goal spec","tasks":[{"id":"a","title":"first","spec":"first spec","touches":["core/store/","cmd/theora/"]},{"id":"b","title":"second","spec":"second spec","touches":["core/store/"],"deps":["a"]},{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["cmd/theora/","core/store/"],"deps":["a","b"]}]}`

func runsStoreWithDefinition(t *testing.T, path, cached, definition string) *Store {
	db, err := sql.Open("sqlite", writerDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if cached != "native" {
		definition = strings.Replace(definition, "  cached_input_tokens INTEGER NOT NULL DEFAULT 0,\n", "", 1)
	}
	if _, err := db.Exec(definition); err != nil {
		t.Fatal(err)
	}
	// These fixtures bypass Open but seed tasks through the current AddGoal API.
	if _, err := db.Exec("ALTER TABLE tasks ADD COLUMN brief TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatal(err)
	}
	if cached == "appended" {
		if err := addCachedColumn(db); err != nil {
			t.Fatal(err)
		}
	}
	return &Store{db: db}
}

func addTasks(t *testing.T, s *Store) graph.TaskRef {
	err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "goal", Spec: "spec"}, []graph.Task{
		{GoalID: "g", ID: "a", Title: "first", Spec: "a spec", Status: graph.ReadyStatus, Touches: []string{"core/graph/"}},
		{GoalID: "g", ID: "b", Title: "second", Spec: "b spec", Status: graph.Pending},
	}, []graph.Edge{{GoalID: "g", From: "a", To: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "a"}
}

func newStore(t *testing.T) *Store {
	s, err := Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func moveTask(t *testing.T, s *Store, ref graph.TaskRef, event graph.Event) graph.Task {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, event)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("KST", 9*3600))); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != tr.To || task.Attempt != tr.Attempt || task.BlockedReason != tr.Reason || task.MergedCommit != tr.MergedCommit {
		t.Fatalf("transition not stored: %+v, %+v", task, tr)
	}
	return task
}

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
