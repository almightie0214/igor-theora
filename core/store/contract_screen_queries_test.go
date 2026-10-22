package store

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScreenQueries(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ScreenEventsCursor", checkScreenEventsCursor},
		{"ScreenRunsHeaders", checkScreenRunsHeaders},
		{"ScreenReadCanceled", checkScreenReadCanceled},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkScreenEventsCursor(t *testing.T) {
	reader, writer, _, a, b := newTaskLogPair(t)
	ctx := t.Context()
	seq, err := reader.ScreenLastSeq(ctx)
	if err != nil || seq != 2 {
		t.Fatalf("cursor=%d err=%v", seq, err)
	}
	request := `{"Model":"m","Effort":"high","Keep":2,"Items":[{"text":"SECRET"}],"Append":[{},{}]}`
	for i, run := range []int64{b, a, b} {
		kind, payload := "note", `{"question":"next"}`
		if i == 0 {
			kind, payload = "model_request", request
		}
		if err := writer.AppendEvent(ctx, run, kind, payload, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	events, err := reader.ScreenEvents(ctx, seq)
	if err != nil || len(events) != 3 {
		t.Fatalf("%+v %v", events, err)
	}
	for i, event := range events {
		if event.Seq != int64(i+3) {
			t.Fatal(events)
		}
	}
	if events[0].RunID != b || events[1].RunID != a {
		t.Fatal(events)
	}
	checkScreenRequest(t, events[0].Payload)
	none, err := reader.ScreenEvents(ctx, 5)
	if err != nil || len(none) != 0 {
		t.Fatalf("%+v %v", none, err)
	}
}

func checkScreenRunsHeaders(t *testing.T) {
	reader, writer, _, a, b := newTaskLogPair(t)
	ctx := t.Context()
	seedScreenRunModels(t, reader, writer, a, b)
	all, err := reader.ScreenRuns(ctx, nil)
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	if all[0].ID != a || all[1].ID != b || all[0].Status != "running" || all[1].Status != "succeeded" || strings.Contains(all[1].Result, "SECRET") || all[0].Model != "codex/last" || all[1].Model != "codex/last" {
		t.Fatal(all)
	}
	checkScreenRunSelection(t, reader, all[1])
}

func seedScreenRunModels(t *testing.T, reader, writer *Store, a, b int64) {
	ctx := t.Context()
	initial, err := reader.ScreenRuns(ctx, []int64{a})
	if err != nil || len(initial) != 1 || initial[0].Model != "" {
		t.Fatalf("before response: %+v %v", initial, err)
	}
	for _, id := range []int64{a, b} {
		for _, model := range []string{"first", "last"} {
			if err := writer.AppendEvent(ctx, id, "model_response", `{"Provider":"codex","Model":"`+model+`"}`, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.FinishRun(ctx, b, "succeeded", "", `{"affected":true,"body":"SECRET"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A finished header uses its stored value even if an event is added later.
	if err := writer.AppendEvent(ctx, b, "model_response", `{"Provider":"codex","Model":"later"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkScreenRunSelection(t *testing.T, reader *Store, run Run) {
	ctx := t.Context()
	selected, err := reader.ScreenRuns(ctx, []int64{run.ID, run.ID, 99999})
	if err != nil || len(selected) != 1 || !reflect.DeepEqual(selected[0], run) {
		t.Fatalf("%+v %v", selected, err)
	}
	empty, err := reader.ScreenRuns(ctx, []int64{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("%+v %v", empty, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := reader.ScreenRuns(canceled, nil); err == nil {
		t.Fatal("canceled run read succeeded")
	}
}

func checkScreenReadCanceled(t *testing.T) {
	reader, _, _, _, _ := newTaskLogPair(t)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := reader.ScreenEvents(canceled, 0); err == nil {
		t.Fatal("canceled read succeeded")
	}
	if _, err := reader.ScreenLastSeq(canceled); err == nil {
		t.Fatal("canceled cursor succeeded")
	}
}

func checkScreenRequest(t *testing.T, payload string) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(payload), &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"Keep": float64(5), "Model": "m", "Effort": "high", "Refresh": false}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("request summary: %s", payload)
	}
}
