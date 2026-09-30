package studio

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func messageFixture(t *testing.T) (*Store, LaneMessageCommand) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "messages.sqlite"))
	m, err := admitSessionFixture(s, context.Background(), manifestFixture(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return s, LaneMessageCommand{Lane: m.Admission.Lane, Run: m.ID, Command: "message-1", Kind: "note", Body: "Consider the failing test evidence."}
}

func TestLaneMessageReceipt(t *testing.T) {
	ctx := context.Background()
	s, c := messageFixture(t)
	first, err := s.SubmitLaneMessage(ctx, c)
	if err != nil || first.State != "waiting" || first.Sequence == 0 {
		t.Fatal(first, err)
	}
	replay, err := s.SubmitLaneMessage(ctx, c)
	if err != nil || first != replay {
		t.Fatal(replay, err)
	}
	c.Body = "changed"
	if _, err := s.SubmitLaneMessage(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.Lane.Room.Project = "foreign"
	if _, err := s.QueryLaneMessages(ctx, c.Lane, c.Run, 0, 100); err == nil {
		t.Fatal("foreign lane accepted")
	}
}

func TestLaneMessageBoundaryReplay(t *testing.T) {
	ctx := context.Background()
	s, c := messageFixture(t)
	if _, err := s.SubmitLaneMessage(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := s.bindLaneMessages(ctx, c.Lane, c.Run, "inv-1"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO studio_loops(run_id,request) VALUES(?, '{}')`, c.Run); err != nil {
		t.Fatal(err)
	}
	batch, err := s.bindLaneMessages(ctx, c.Lane, c.Run, "inv-1")
	if err != nil || len(batch) != 1 || batch[0].Invocation != "inv-1" {
		t.Fatal(batch, err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.bindLaneMessages(ctx, c.Lane, c.Run, "inv-1")
	if err != nil || !reflect.DeepEqual(batch, again) {
		t.Fatal(again, err)
	}
	assertEmptyMessageBoundary(t, reopened, c)
}

func assertEmptyMessageBoundary(t *testing.T, s *Store, c LaneMessageCommand) {
	t.Helper()
	ctx := context.Background()
	next, err := s.bindLaneMessages(ctx, c.Lane, c.Run, "inv-2")
	if err != nil || len(next) != 0 {
		t.Fatal(next, err)
	}
	c.Command, c.Body = "late", "queued during invocation"
	if _, err := s.SubmitLaneMessage(ctx, c); err != nil {
		t.Fatal(err)
	}
	same, err := s.bindLaneMessages(ctx, c.Lane, c.Run, "inv-2")
	if err != nil || len(same) != 0 {
		t.Fatal("empty boundary changed", same, err)
	}
}

func TestLaneMessageRefusal(t *testing.T) {
	ctx := context.Background()
	s, c := messageFixture(t)
	for _, kind := range []string{"goal_change", "input_change", "authority_change"} {
		c.Command, c.Kind = kind, kind
		rejected, err := s.SubmitLaneMessage(ctx, c)
		if err != nil || rejected.State != "rejected" || rejected.Reason != "flow_new_admission_required" {
			t.Fatal(rejected, err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO studio_loops(run_id,request,result) VALUES(?, '{}', '{}')`, c.Run); err != nil {
		t.Fatal(err)
	}
	c.Command, c.Kind = "terminal", "note"
	rejected, err := s.SubmitLaneMessage(ctx, c)
	if err != nil || rejected.State != "rejected" || rejected.Reason != "run_closed" {
		t.Fatal(rejected, err)
	}
}
