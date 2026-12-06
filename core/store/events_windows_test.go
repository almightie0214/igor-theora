package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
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
	_, err = writer.AddTask("t", "repo", "main", map[string]string{"outcome": "first"})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-awoke; err != nil {
		t.Fatal(err)
	}
	rows, err := reader.Events(0, 10)
	if err != nil || len(rows) != 1 || rows[0].Kind != "task_status" {
		t.Fatalf("after wake: %+v %v", rows, err)
	}
	after := rows[0].ID
	check := func(err error, kinds ...string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		rows, err := reader.Events(after, 20)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range rows {
			if v.ID <= after || v.Role != "harness" || v.Task != "t" {
				t.Fatal(v)
			}
			after = v.ID
			got = append(got, v.Kind)
		}
		if !slices.Equal(got, kinds) {
			t.Fatalf("events %v, want %v", got, kinds)
		}
	}
	d := store.Decision{Kind: "decision", Actor: "harness", Choice: "선택", Reason: "원인", RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	_, err = writer.AddTask("t", "repo", "main", map[string]string{"outcome": "second"})
	check(err, "task_status")
	check(writer.StartTask("t", "dir", "ref", "work"), "task_status")
	check(writer.StartRound("t", 1))
	d.Round = 1
	check(writer.Decision("t", d), "decision")
	check(writer.StartPiece("t", 1, "p", "text", true, "start"), "piece")
	check(writer.PieceStatus("t", "p", "asking"), "piece")
	check(writer.FinishPiece("t", "p", "done", "end", nil, &store.Pin{Command: "test", Decision: d}), "decision", "piece")
	check(writer.RestartPiece("t", "p"), "piece")
	check(writer.FinishRound("t", 1, store.RoundResult{Decision: &d}), "decision", "round_end")
	check(writer.TaskStatus("t", "landing"), "task_status")
	d.Kind = "landing"
	check(writer.SaveLanding("t", "repo", "main", 1, store.Landing{Commit: "ok"}, &d), "decision", "landing")
	_, err = writer.Tell("t", "내용")
	check(err, "message")
	check(writer.Delivered("t", 1), "message")
	check(writer.Delivered("t", 1))
	check(writer.StopTask("t", "canceled", "중단 원인"), "decision", "task_status")
	detail, err := reader.History("t")
	if err != nil {
		t.Fatal(err)
	}
	last := detail.Decisions[len(detail.Decisions)-1]
	if last.Kind != "stop" || last.Choice != "canceled" || last.Reason != "중단 원인" {
		t.Fatal(last)
	}
	d.Kind = "intervention"
	check(writer.ResumeTask("t", "work", d), "decision", "task_status")
	check(writer.StopTask("t", "passed", ""), "task_status")
}
func TestEventInsertFailureRollsBackState(t *testing.T) {
	home := testdir.New(t)
	s, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.AddTask("t", "repo", "main", nil); err != nil {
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
	if err := s.StopTask("t", "error", "original cause"); err == nil {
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
