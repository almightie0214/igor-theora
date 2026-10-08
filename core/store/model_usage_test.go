package store

import (
	"context"
	"errors"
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
