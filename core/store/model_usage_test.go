package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestStoreModelUsage(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	samples := []struct{ kind, payload string }{
		{"model_response", `{"Provider":"codex","Model":"m","Account":"codex","Usage":{"Input":100,"CachedInput":70,"Output":5},"Tried":[{"Provider":"xai","Model":"m","Account":"xai","Usage":{"Input":40,"CachedInput":10,"Output":2}}]}`},
		{"model_response", `{"Provider":"codex","Model":"m","Account":"codex-2","Usage":{"Input":20,"CachedInput":10,"Output":3}}`},
		{"model_response", `{"Usage":{"Input":7,"CachedInput":2,"Output":1}}`},
		{"note", `{"provider_tried":[{"Provider":"xai","Model":"m","Account":"xai-2","Usage":{"Input":10,"CachedInput":0,"Output":1}},{"Provider":"codex","Model":"n","Usage":{"Input":5,"Output":2}}]}`},
		{"note", `{"other":"not usage"}`},
		{"model_request", `{"Provider":"codex","Model":"ignored"}`},
	}
	for _, sample := range samples {
		if err := s.AppendEvent(ctx, id, sample.kind, sample.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ModelUsage(ctx)
	want := []ModelUsageRow{{ID: "codex/m", Responses: 2, Input: 120, Cached: 80, Output: 8}, {ID: "codex/n", Responses: 1, Input: 5, Output: 2}, {ID: "xai/m", Responses: 2, Input: 50, Cached: 10, Output: 3}, {ID: "기록 전", Input: 7, Cached: 2, Output: 1}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("usage: %+v %v", rows, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.ModelUsage(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestStoreModelUsageNullTried(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	// A successful response marshals a nil tried slice as JSON null, not an array.
	samples := []string{
		`{"Provider":"codex","Model":"m","Account":"codex","Usage":{"Input":20,"CachedInput":5,"Output":2},"Tried":null}`,
		`{"Provider":"codex","Model":"m","Account":"codex","Usage":{"Input":4,"Output":1},"Tried":[]}`,
	}
	for _, payload := range samples {
		if err := s.AppendEvent(ctx, id, "model_response", payload, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AppendEvent(ctx, id, "note", `{"provider_tried":null}`, at); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ModelUsage(ctx)
	want := []ModelUsageRow{{ID: "codex/m", Responses: 2, Input: 24, Cached: 5, Output: 3}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("null tried: %+v %v", rows, err)
	}
}

func TestStoreModelUsageEmpty(t *testing.T) {
	rows, err := newStore(t).ModelUsage(context.Background())
	if err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty: %+v %v", rows, err)
	}
}

func insertModelUsageSamples(t *testing.T, s *Store) int64 {
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	samples := []struct{ kind, payload string }{
		{"model_response", `{"Provider":"codex","Model":"m","Usage":{"Input":100,"CachedInput":70,"Output":5},"Tried":[{"Provider":"xai","Model":"m","Usage":{"Input":40,"CachedInput":10,"Output":2}},{"Provider":"codex","Model":"m","Usage":{"Input":3,"Output":1}}]}`},
		{"model_response", `{"Provider":"codex","Model":"m","Usage":{"Input":20,"CachedInput":10,"Output":3},"Tried":null}`},
		{"model_response", `{"Usage":{"Input":7,"CachedInput":2,"Output":1}}`},
		{"model_response", `{"Provider":"claude","Model":"n","Tried":{"Model":"ignored"}}`},
		{"note", `{"provider_tried":[{"Provider":"xai","Model":"m","Usage":{"Input":10,"Output":1}}]}`},
		{"note", `{"provider_tried":null}`},
		{"note", `{"provider_tried":{"Model":"ignored"}}`},
		{"model_request", `not JSON: unused by model usage`},
	}
	for _, sample := range samples {
		if err := s.AppendEvent(ctx, id, sample.kind, sample.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	// Use the direct INSERT note path used by Task actions, not AppendEvent.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx, &err)
	if err = appendAction(ctx, tx, ref, map[string]any{"action": "tell", "text": "a note"}, at); err != nil {
		t.Fatal(err)
	}
	payload := json.RawMessage(`{"provider_tried":[{"Provider":"codex","Model":"m","Usage":{"Input":5,"CachedInput":1,"Output":2}},{"Usage":{"Input":2}}]}`)
	if err = appendNote(ctx, tx, id, payload, at); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return id
}

func allModelUsage(t *testing.T, s *Store) []ModelUsageRow {
	rows, err := s.db.Query(modelUsageAll)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	result := []ModelUsageRow{}
	for rows.Next() {
		var row ModelUsageRow
		if err := rows.Scan(&row.ID, &row.Responses, &row.Input, &row.Cached, &row.Output); err != nil {
			t.Fatal(err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func checkModelUsage(t *testing.T, s *Store, want []ModelUsageRow) {
	got, err := s.ModelUsage(context.Background())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("model usage: %+v, %v; want %+v", got, err, want)
	}
}

func TestStoreModelUsageTable(t *testing.T) {
	s := newStore(t)
	id := insertModelUsageSamples(t, s)
	want := allModelUsage(t, s)
	checkModelUsage(t, s, want)
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := appendNote(ctx, tx, id, json.RawMessage(`{"provider_tried":[{"Provider":"xai","Model":"m","Usage":{"Input":99}}]}`), time.Time{}); err != nil {
		t.Fatal(err)
	}
	var input int64
	if err := tx.QueryRow("SELECT input FROM model_usage WHERE id='xai/m'").Scan(&input); err != nil || input != 149 {
		t.Fatalf("usage inside event transaction: %d, %v", input, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	checkModelUsage(t, s, want)
	if got := allModelUsage(t, s); !reflect.DeepEqual(got, want) {
		t.Fatalf("rolled back event persisted: %+v", got)
	}
	if err := s.AppendEvent(ctx, id, "model_response", `{bad JSON`, time.Time{}); err == nil {
		t.Fatal("malformed usage event accepted")
	}
	if err := s.AppendEvent(ctx, id+100, "model_response", `{"Model":"absent-run"}`, time.Time{}); err == nil {
		t.Fatal("event without run accepted")
	}
	checkModelUsage(t, s, want)
	// Disable writes to the totals and add an event the old JSON scan cannot read.
	// ModelUsage must still read only the accumulated table.
	if _, err := s.db.Exec("DROP TRIGGER model_usage_add"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "note", `not JSON`, time.Time{}); err != nil {
		t.Fatal(err)
	}
	checkModelUsage(t, s, want)
}

func partialModelUsage(t *testing.T, s *Store) {
	if _, err := s.db.Exec(`DROP TRIGGER model_usage_add;
 DELETE FROM model_usage;
 INSERT INTO model_usage VALUES('codex/m',1,100,70,5);`); err != nil {
		t.Fatal(err)
	}
}

func TestStoreModelUsageBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	insertModelUsageSamples(t, s)
	want := allModelUsage(t, s)
	partialModelUsage(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		checkModelUsage(t, s, want)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// Reset the incomplete fill so the simultaneous openers must fill, not just read.
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	partialModelUsage(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	type opened struct {
		s   *Store
		err error
	}
	start := make(chan struct{})
	results := make(chan opened, 2)
	for range 2 {
		go func() {
			<-start
			s, err := Open(path)
			results <- opened{s, err}
		}()
	}
	close(start)
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Error(result.err)
			continue
		}
		checkModelUsage(t, result.s, want)
		if err := result.s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStoreModelUsageBackfillFailure(t *testing.T) {
	s := newStore(t)
	id := insertModelUsageSamples(t, s)
	want := allModelUsage(t, s)
	partialModelUsage(t, s)
	before, err := s.ModelUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), id, "model_response", `{bad JSON`, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := ensureModelUsage(s.db); err == nil {
		t.Fatal("fill with malformed event succeeded")
	}
	checkModelUsage(t, s, before)
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name='model_usage_add'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed fill created trigger: %d, %v", count, err)
	}
	if _, err := s.db.Exec("DELETE FROM events WHERE payload='{bad JSON'"); err != nil {
		t.Fatal(err)
	}
	if err := ensureModelUsage(s.db); err != nil {
		t.Fatal(err)
	}
	checkModelUsage(t, s, want)
}
