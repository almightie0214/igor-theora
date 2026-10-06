package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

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

func TestReplaceRequestPayloadsIsAtomic(t *testing.T) {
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

func TestCompactEventsVacuumAndFileBytes(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ctx := context.Background()
	id := compactStoreRun(t, s, 1)
	large := json.RawMessage(`{"Items":["` + strings.Repeat("data", 100000) + `"]}`)
	if err := s.ReplaceRequestPayloads(ctx, id, []json.RawMessage{large, large}); err != nil {
		t.Fatal(err)
	}
	path, err := s.databaseFile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.databaseBytes(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := s.CompactEvents(ctx, func([]Event) ([]json.RawMessage, error) {
		return []json.RawMessage{json.RawMessage(`{"Keep":0,"Append":[]}`), json.RawMessage(`{"Keep":0,"Append":[]}`)}, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stats.BeforeBytes != before || stats.AfterBytes != info.Size() || stats.AfterBytes >= stats.BeforeBytes {
		t.Fatalf("database did not shrink or sizes differ: %+v, file bytes=%d", stats, info.Size())
	}
	var freePages int
	if err := s.db.QueryRow("PRAGMA freelist_count").Scan(&freePages); err != nil || freePages != 0 {
		t.Fatalf("vacuum left free pages: %d, %v", freePages, err)
	}
}

func TestCompactEventsContinuesAfterFailures(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ids := []int64{compactStoreRun(t, s, 1), compactStoreRun(t, s, 2), compactStoreRun(t, s, 3), compactStoreRun(t, s, 4)}
	ctx := context.Background()
	before, err := s.Events(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_run BEFORE UPDATE OF payload ON events WHEN OLD.run_id=%d BEGIN SELECT RAISE(ABORT,'injected write failure'); END`, ids[1])); err != nil {
		t.Fatal(err)
	}
	var reports []int64
	var visited []int64
	stats, err := s.CompactEvents(ctx, func(events []Event) ([]json.RawMessage, error) {
		id := events[0].RunID
		visited = append(visited, id)
		switch id {
		case ids[0]:
			return nil, errors.New("injected conversion failure")
		case ids[3]:
			return nil, nil
		default:
			return []json.RawMessage{json.RawMessage(`{"Keep":0,"Append":[]}`), json.RawMessage(`{"Keep":0,"Append":[]}`)}, nil
		}
	}, func(id int64, err error) {
		if err == nil {
			t.Fatal("nil failure report")
		}
		reports = append(reports, id)
	})
	if err != nil || stats.Changed != 1 || stats.Failed != 2 || stats.Skipped != 1 || stats.BeforeBytes <= 0 || stats.AfterBytes <= 0 {
		t.Fatalf("compact stats=%+v error=%v", stats, err)
	}
	if !reflect.DeepEqual(visited, ids) || !reflect.DeepEqual(reports, ids[:2]) {
		t.Fatalf("visited=%v reports=%v", visited, reports)
	}
	after, err := s.Events(ctx, ids[0])
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("conversion failure changed run: %v", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.CompactEvents(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled operation: %v", err)
	}
}
