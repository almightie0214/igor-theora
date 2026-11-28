package store

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestScreenQueries(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ScreenEventsCursor", checkScreenEventsCursor},
		{"ScreenRequestInputs", checkScreenRequestInputs},
		{"ScreenResponseProjection", checkScreenResponseProjection},
		{"ScreenResponseInputs", checkScreenResponseInputs},
		{"ScreenRunsHeaders", checkScreenRunsHeaders},
		{"ScreenReadCanceled", checkScreenReadCanceled},
		{"TaskTitles", checkScreenTaskTitles},
		{"GoalTitles", checkScreenGoalTitles},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkScreenGoalTitles(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ctx := t.Context()
	if err := s.AddGoal(ctx, graph.Goal{Title: "other", Summary: "not a title", Spec: "spec"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	first, err := s.Goal(ctx, "G-1")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Goal(ctx, "G-2")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		ids  []string
		want map[string]GoalTitle
	}{
		{"nil", nil, map[string]GoalTitle{}},
		{"empty", []string{}, map[string]GoalTitle{}},
		{"missing", []string{"missing"}, map[string]GoalTitle{}},
		{"selected", []string{"G-2", "G-2", "missing"}, map[string]GoalTitle{"G-2": {Seq: other.Seq, Title: "other"}}},
		{"multiple", []string{"G-2", "G-1"}, map[string]GoalTitle{"G-1": {Seq: first.Seq, Title: "goal"}, "G-2": {Seq: other.Seq, Title: "other"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.GoalTitles(ctx, tc.ids)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("titles=%+v err=%v want=%+v", got, err, tc.want)
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.GoalTitles(canceled, []string{"G-1"}); err == nil {
		t.Fatal("canceled goal title read succeeded")
	}
}

func checkScreenTaskTitles(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ctx := t.Context()
	if err := s.AddGoal(ctx, graph.Goal{Title: "other", Spec: "spec"}, []graph.Task{
		{Title: "other first", Spec: "spec", Status: graph.ReadyStatus},
	}, nil); err != nil {
		t.Fatal(err)
	}
	first, err := s.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-2"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: "T-4"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		refs []graph.TaskRef
		want map[string]TaskTitle
	}{
		{"nil", nil, map[string]TaskTitle{}},
		{"empty", []graph.TaskRef{}, map[string]TaskTitle{}},
		{"selected", []graph.TaskRef{{GoalID: "G-1", ID: "T-2"}, {GoalID: "G-2", ID: "T-4"}, {GoalID: "G-1", ID: "T-2"}, {GoalID: "missing", ID: "T-4"}, {GoalID: "G-1", ID: "missing"}}, map[string]TaskTitle{"G-1/T-2": {Seq: first.Seq, Title: "second"}, "G-2/T-4": {Seq: other.Seq, Title: "other first"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.TaskTitles(ctx, tc.refs)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("titles=%+v err=%v want=%+v", got, err, tc.want)
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.TaskTitles(canceled, []graph.TaskRef{{GoalID: "G-1", ID: "T-1"}}); err == nil {
		t.Fatal("canceled task title read succeeded")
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
	got := []string{events[1].Kind, events[1].Payload, events[2].Kind, events[2].Payload}
	if !reflect.DeepEqual(got, []string{"note", `{"question":"next"}`, "note", `{"question":"next"}`}) {
		t.Fatalf("notes: %v", got)
	}
	checkScreenRequest(t, events[0].Payload)
	none, err := reader.ScreenEvents(ctx, 5)
	if err != nil || len(none) != 0 {
		t.Fatalf("%+v %v", none, err)
	}
}

func checkScreenRequestInputs(t *testing.T) {
	reader, writer, _, run, _ := newTaskLogPair(t)
	ctx := t.Context()
	for _, inputs := range []string{
		`[{"id":59,"kind":"human_answer","question":23}]`,
		`[{"id":59,"kind":"human_answer","question":23},{"id":60,"kind":"tell","question":0}]`,
	} {
		seq, err := reader.ScreenLastSeq(ctx)
		designError(t, err, nil)
		payload := `{"Model":"m","Effort":"high","Keep":2,"Items":[{"text":"SECRET"}],"Append":[{},{}],"Inputs":` + inputs + `}`
		designError(t, writer.AppendEvent(ctx, run, "model_request", payload, designAt()), nil)
		events, err := reader.ScreenEvents(ctx, seq)
		if err != nil || len(events) != 1 {
			t.Fatalf("events=%+v err=%v", events, err)
		}
		var fields map[string]json.RawMessage
		designError(t, json.Unmarshal([]byte(events[0].Payload), &fields), nil)
		if string(fields["Inputs"]) != inputs {
			t.Fatalf("projected inputs=%s; want=%s", fields["Inputs"], inputs)
		}
		delete(fields, "Inputs")
		raw, err := json.Marshal(fields)
		designError(t, err, nil)
		checkScreenRequest(t, string(raw))
	}
}

func checkScreenResponseProjection(t *testing.T) {
	reader, writer, _, run, _ := newTaskLogPair(t)
	ctx := t.Context()
	seq, err := reader.ScreenLastSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"Provider":"codex","Model":"A","Account":"main","Served":["B","A"],` +
		`"ModelHeaders":{"OpenAI-Model":["B","A"],"X-Models-Etag":["etag"]},` +
		`"Cache":{"PrevInput":123,"Extra":{"a":true}},"Refresh":true,` +
		`"Usage":{"Input":150,"CachedInput":100,"Output":3},"Extra":{"unknown":[null,9007199254740993],"duplicate":1,"duplicate":2},` +
		`"Items":[{"type":"message","role":"assistant","content":[{"text":"` + strings.Repeat("가", 100) + `"},{"text":"` + strings.Repeat("나", 80) + `"}]},` +
		`{"type":"reasoning","secret":"hidden"},{"type":"function_call","name":"run","arguments":"long"}]}`
	if err := writer.AppendEvent(ctx, run, "model_response", payload, time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := reader.ScreenEvents(ctx, seq)
	if err != nil || len(events) != 1 {
		t.Fatalf("projection events=%+v err=%v", events, err)
	}
	var original, projected map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &projected); err != nil {
		t.Fatal(err)
	}
	wantItems := `[{"type":"message","content":[{"text":"` + strings.Repeat("가", 100) + strings.Repeat("나", 61) + `"}]},` +
		`{"type":"function_call","content":[{"text":null}]}]`
	if string(projected["Items"]) != wantItems {
		t.Fatalf("items=%s want=%s", projected["Items"], wantItems)
	}
	delete(original, "Items")
	delete(projected, "Items")
	if !reflect.DeepEqual(projected, original) {
		t.Fatalf("projection fields=%s; original=%s", events[0].Payload, payload)
	}
	stored, err := reader.Events(ctx, run)
	if err != nil || len(stored) == 0 || stored[len(stored)-1].Payload != payload {
		t.Fatalf("stored events=%+v err=%v", stored, err)
	}
}

func checkScreenResponseInputs(t *testing.T) {
	reader, writer, _, run, _ := newTaskLogPair(t)
	ctx := t.Context()
	cases := []struct{ name, payload, want string }{
		{"missing", `{"Model":"m"}`, `{"Model":"m"}`},
		{"null", `{"Items":null,"Model":"m"}`, `{"Items":null,"Model":"m"}`},
		{"empty", `{"Items":[],"Model":"m"}`, `{"Items":[],"Model":"m"}`},
		{"not array", `{"Items":"invalid","Model":"m"}`, `{"Items":"invalid","Model":"m"}`},
		{"non-object", `[]`, `[]`},
		{"invalid JSON", `{"Items":[`, `{"Items":[`},
		{"invalid items", `{"Items":["bad",42,null,{"type":"message","content":["bad",{"text":"ok"}]},{"type":"function_call"}]}`,
			`{"Items":[{"type":"message","content":[{"text":"ok"}]},{"type":"function_call","content":[{"text":null}]}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seq, err := reader.ScreenLastSeq(ctx)
			if err != nil {
				t.Fatal(err)
			}
			payload := tc.payload
			if !json.Valid([]byte(payload)) {
				payload = `{}`
			}
			if err := writer.AppendEvent(ctx, run, "model_response", payload, time.Now()); err != nil {
				t.Fatal(err)
			}
			if payload != tc.payload {
				if _, err := writer.db.ExecContext(ctx, `UPDATE events SET payload=? WHERE seq=?`, tc.payload, seq+1); err != nil {
					t.Fatal(err)
				}
			}
			events, err := reader.ScreenEvents(ctx, seq)
			if err != nil || len(events) != 1 || events[0].Payload != tc.want {
				t.Fatalf("events=%+v err=%v, want=%s", events, err, tc.want)
			}
		})
	}
}

func checkScreenRunsHeaders(t *testing.T) {
	reader, writer, _, a, b := newTaskLogPair(t)
	ctx := t.Context()
	seedScreenRunModels(t, reader, writer, a, b)
	all, err := reader.ScreenRuns(ctx, nil, 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	if all[0].ID != a || all[1].ID != b || all[0].Status != "running" || all[1].Status != "succeeded" || strings.Contains(all[1].Result, "SECRET") || all[0].Model != "codex/last" || all[1].Model != "codex/last" {
		t.Fatal(all)
	}
	checkScreenRunSelection(t, reader, all)
	plan := humanQuestionPlan(t, reader.db, screenRunsSQL, "[1,2]", a)
	t.Log(plan)
	if !strings.Contains(plan, "SEARCH r USING INTEGER PRIMARY KEY (rowid=?)") || !strings.Contains(plan, "SEARCH runs USING INTEGER PRIMARY KEY (rowid>?)") || strings.Contains(plan, "SCAN r") {
		t.Fatal("specified runs must use primary-key lookups:\n" + plan)
	}
}

func seedScreenRunModels(t *testing.T, reader, writer *Store, a, b int64) {
	ctx := t.Context()
	initial, err := reader.ScreenRuns(ctx, []int64{a}, b)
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
	if err := writer.FinishRun(ctx, b, "succeeded", "", `{"passed":true,"body":"SECRET"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A finished header uses its stored value even if an event is added later.
	if err := writer.AppendEvent(ctx, b, "model_response", `{"Provider":"codex","Model":"later"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkScreenRunSelection(t *testing.T, reader *Store, all []Run) {
	ctx := t.Context()
	a, b := all[0], all[1]
	for _, tc := range []struct {
		name  string
		ids   []int64
		after int64
		want  []Run
	}{
		{"all", nil, 0, all},
		{"ids only", []int64{b.ID, b.ID, 99999}, b.ID, []Run{b}},
		{"after only", nil, a.ID, []Run{b}},
		{"both", []int64{a.ID, b.ID}, a.ID, all},
		{"empty", []int64{}, b.ID, []Run{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, err := reader.ScreenRuns(ctx, tc.ids, tc.after)
			if err != nil || !reflect.DeepEqual(selected, tc.want) {
				t.Fatalf("runs=%+v err=%v; want %+v", selected, err, tc.want)
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := reader.ScreenRuns(canceled, nil, 0); err == nil {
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
