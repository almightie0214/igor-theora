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

func TestTaskInputDelivery(t *testing.T) {
	for _, row := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"before run, request boundary and new attempt", checkInputRequestBoundary},
		{"request and consumption rollback", checkInputRequestRollback},
		{"inactive retains queued inputs", checkInputInactive},
		{"reopen retains committed request and delivery", checkInputRequestReopen},
		{"durable stop rejects request and retains inputs", checkInputRequestStopped},
	} {
		t.Run(row.name, row.check)
	}
}

func startInputRun(t *testing.T, s *Store, ref graph.TaskRef) int64 {
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: task.Attempt, Round: 1, Stage: "implement", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func activeInputStore(t *testing.T, s *Store) graph.TaskRef {
	ref := addTasks(t, s)
	if _, err := s.db.Exec(`UPDATE run_control SET task_inputs_active=1`); err != nil {
		t.Fatal(err)
	}
	return ref
}

func inputIDs(t *testing.T, s *Store, run int64, bodies []string) []int64 {
	inputs, err := s.PendingTaskInputs(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(inputs))
	ids := make([]int64, 0, len(inputs))
	for _, input := range inputs {
		got = append(got, input.Body)
		ids = append(ids, input.ID)
		if input.Kind != "tell" {
			t.Fatalf("kind: %q", input.Kind)
		}
	}
	if !reflect.DeepEqual(got, bodies) {
		t.Fatalf("pending: %v; want %v", got, bodies)
	}
	return ids
}

func checkInputRequestBoundary(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "first", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM runs`, 0)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	ids := inputIDs(t, s, run, []string{"first"})
	if err := s.Tell(ctx, ref, "after snapshot", "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendTaskRequest(ctx, run, `{"Items":[{"role":"user","content":[{"type":"input_text","text":"first"}]}]}`, ids, time.Now()); err != nil {
		t.Fatal(err)
	}
	inputIDs(t, s, run, []string{"after snapshot"})
	if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, `{}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	next := startInputRun(t, s, ref)
	inputIDs(t, s, next, []string{"after snapshot"})
	if err := s.AppendTaskRequest(ctx, run, `{}`, nil, time.Now()); err == nil {
		t.Fatal("closed implementation accepted request")
	}
}

func checkInputRequestRollback(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "queued", "human"); err != nil {
		t.Fatal(err)
	}
	ids := inputIDs(t, s, run, []string{"queued"})
	for _, trigger := range []string{
		`CREATE TRIGGER reject_delivery BEFORE INSERT ON events WHEN NEW.kind='model_request' BEGIN SELECT RAISE(ABORT,'request failure'); END`,
		`CREATE TRIGGER reject_delivery BEFORE UPDATE ON task_inputs BEGIN SELECT RAISE(ABORT,'consumption failure'); END`,
	} {
		if _, err := s.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendTaskRequest(ctx, run, `{}`, ids, time.Now()); err == nil {
			t.Fatal("accepted rejected write")
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 0)
		inputIDs(t, s, run, []string{"queued"})
		if _, err := s.db.Exec(`DROP TRIGGER reject_delivery`); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Tell(ctx, graph.TaskRef{GoalID: "g", ID: "b"}, "other task", "human"); err != nil {
		t.Fatal(err)
	}
	var otherID int64
	if err := s.db.QueryRow(`SELECT id FROM task_inputs WHERE task_id='b'`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]int64{{ids[0], ids[0]}, {ids[0], -1}, {ids[0], otherID}} {
		if err := s.AppendTaskRequest(ctx, run, `{}`, bad, time.Now()); err == nil {
			t.Fatal("accepted duplicate, missing or other Task input")
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 0)
		inputIDs(t, s, run, []string{"queued"})
	}
	if err := s.AppendTaskRequest(ctx, run, `{}`, ids, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendTaskRequest(ctx, run, `{}`, ids, time.Now()); err == nil {
		t.Fatal("consumed input accepted twice")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 1)
}

func checkInputInactive(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "before", "human"); !errors.Is(err, ErrTellNotStarted) {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	if err := s.Tell(ctx, ref, "inactive", "human"); err != nil {
		t.Fatal(err)
	}
	inputIDs(t, s, run, []string{})
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE delivered_run IS NULL`, 1)
	if err := s.AppendTaskRequest(ctx, run, `{}`, []int64{1}, time.Now()); err == nil {
		t.Fatal("inactive input consumed")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 0)
}

func checkInputRequestStopped(t *testing.T) {
	for _, row := range []struct {
		name, change string
	}{
		{"deselected", `execution_selected=0`},
		{"user stop", `status='paused',pause_reason='user_stop'`},
		{"not running", `status='blocked'`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref := activeInputStore(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			run := startInputRun(t, s, ref)
			ctx := context.Background()
			if err := s.Tell(ctx, ref, "queued before stop", "human"); err != nil {
				t.Fatal(err)
			}
			ids := inputIDs(t, s, run, []string{"queued before stop"})
			before, err := s.Events(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`UPDATE tasks SET ` + row.change + ` WHERE goal_id='g' AND id='a'`); err != nil {
				t.Fatal(err)
			}
			for _, included := range [][]int64{ids, nil} {
				if err := s.AppendTaskRequest(ctx, run, `{}`, included, time.Now()); !errors.Is(err, ErrTaskInputStopped) {
					t.Fatalf("stopped request: %v", err)
				}
				after, err := s.Events(ctx, run)
				if err != nil || !reflect.DeepEqual(before, after) {
					t.Fatalf("stopped request changed events: %v %v", after, err)
				}
				inputIDs(t, s, run, []string{"queued before stop"})
			}
			if _, err := s.db.Exec(`UPDATE tasks SET status='running',execution_selected=1 WHERE goal_id='g' AND id='a'`); err != nil {
				t.Fatal(err)
			}
			if err := s.AppendTaskRequest(ctx, run, `{}`, nil, time.Now()); err != nil {
				t.Fatalf("selected empty request: %v", err)
			}
			inputIDs(t, s, run, []string{"queued before stop"})
			inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 1)
		})
	}
}

func checkInputRequestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inputs.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "durable", "human"); err != nil {
		t.Fatal(err)
	}
	ids := inputIDs(t, s, run, []string{"durable"})
	const payload = `{"Keep":0,"Append":[{"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"durable"}]}}]}`
	if err := s.AppendTaskRequest(ctx, run, payload, ids, time.Now()); err != nil {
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
	inputIDs(t, s, run, []string{})
	events, err := s.Events(ctx, run)
	if err != nil || len(events) != 2 || events[1].Kind != "model_request" || events[1].Payload != payload {
		t.Fatalf("committed request unavailable: %+v %v", events, err)
	}
}
