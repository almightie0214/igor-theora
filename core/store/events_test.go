package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestCommittedEventStream(t *testing.T) {
	home := testdir.New(t)
	writer, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	awoke := make(chan error, 1)
	go func() { awoke <- reader.WaitChange(ctx) }()
	id, err := writer.AddTask("repo", "main", map[string]string{"outcome": "first"})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-awoke; err != nil {
		t.Fatal(err)
	}
	rows, err := reader.Events(0, 10)
	if err != nil || len(rows) == 0 {
		t.Fatalf("after wake: %+v %v", rows, err)
	}
	after := rows[len(rows)-1].ID
	if err := writer.StopTask(id, "canceled", "중단 원인"); err != nil {
		t.Fatal(err)
	}
	rows, err = reader.Events(after, 20)
	if err != nil || len(rows) == 0 {
		t.Fatalf("after stop: %+v %v", rows, err)
	}
	for _, event := range rows {
		if event.ID <= after || event.Task != id {
			t.Fatal(event)
		}
		after = event.ID
	}
	checkStopDecision(t, reader, id)
}

func checkStopDecision(t *testing.T, reader *store.Store, id string) {
	t.Helper()
	detail, err := reader.History(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, decision := range detail.Decisions {
		if decision.Kind == "stop" && decision.Choice == "canceled" && decision.Reason == "중단 원인" {
			return
		}
	}
	t.Fatal("missing stop decision", detail.Decisions)
}

func TestEventInsertFailureRollsBackState(t *testing.T) {
	home := testdir.New(t)
	s, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, err := s.AddTask("repo", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "data", "theora.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER reject_event BEFORE INSERT ON events WHEN NEW.kind='task_status' BEGIN SELECT RAISE(ABORT,'event failed');END"); err != nil {
		t.Fatal(err)
	}
	if err := s.StopTask(id, "error", "original cause"); err == nil {
		t.Fatal("expected rollback")
	}
	var status string
	var decisions, events int
	if err := db.QueryRow("SELECT status,(SELECT count(*) FROM decisions),(SELECT count(*) FROM events) FROM tasks").Scan(&status, &decisions, &events); err != nil {
		t.Fatal(err)
	}
	if status != "waiting" || decisions != 0 || events != 1 {
		t.Fatal(status, decisions, events)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(s.WaitChange(ctx), context.Canceled) {
		t.Fatal("wait ignored cancellation")
	}
}

func TestWaitChangeAfterCancellation(t *testing.T) {
	s, err := store.Open(testdir.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	idle, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if err := s.WaitChange(idle); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("idle wait: %v", err)
	}
	if _, err := s.AddTask("repo", "main", nil); err != nil {
		t.Fatal(err)
	}
	next, cancelNext := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancelNext()
	if err := s.WaitChange(next); err != nil {
		t.Fatal(err)
	}
}
