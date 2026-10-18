package store

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRequestReferences(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	id := compactStoreRun(t, s, 1)
	ctx := context.Background()
	before, err := s.Events(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	payloads := []json.RawMessage{json.RawMessage(`{"Keep":0,"Append":[]}`), json.RawMessage(`{"Keep":0,"Append":[]}`)}
	for _, invalid := range [][]json.RawMessage{nil, payloads[:1], {payloads[0], json.RawMessage(`{`)}} {
		if err := s.ReplaceRequestPayloads(ctx, id, invalid); err == nil {
			t.Fatal("accepted invalid payload list")
		}
	}
	if _, err := s.db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_second BEFORE UPDATE OF payload ON events WHEN OLD.seq=%d BEGIN SELECT RAISE(ABORT,'injected write failure'); END`, before[2].Seq)); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceRequestPayloads(ctx, id, payloads); err == nil || !strings.Contains(err.Error(), "injected write failure") {
		t.Fatalf("write failure: %v", err)
	}
	after, err := s.Events(ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("partial update: %+v, %v", after, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_second"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceRequestPayloads(ctx, id, payloads); err != nil {
		t.Fatal(err)
	}
	after, err = s.Events(ctx, id)
	before[0].Payload, before[2].Payload = string(payloads[0]), string(payloads[1])
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("metadata or non-request changed: %+v, %v", after, err)
	}
	if err := s.ReplaceRequestPayloads(ctx, id+1, payloads); err == nil {
		t.Fatal("accepted unknown run")
	}
}

func compactStoreRun(t *testing.T, s *Store, round int) int64 {
	at := time.Date(2026, 10, 7, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(context.Background(), Run{GoalID: "g", TaskID: "a", Stage: "implement", Attempt: 1, Round: round, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"model_request", "note", "model_request"} {
		if err := s.AppendEvent(context.Background(), id, kind, `{"Items":[]}`, at); err != nil {
			t.Fatal(err)
		}
	}
	return id
}
