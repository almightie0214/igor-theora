package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsoleTaskBrief(t *testing.T) {
	dir, s := projectStore(t)
	want := map[string]string{"why": "왜 <태그>", "what": "**무엇**", "how": "`어떻게`"}
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"id":"g","title":"G","spec":"goal","tasks":[{"id":"a","title":"A","spec":"task","touches":["core/"],"brief":` + string(encoded) + `},{"id":"b","title":"B","spec":"task","touches":["core/"]}]}`)
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		var row map[string]json.RawMessage
		text := consoleGet(t, s, dir, "/api/task/g/"+id)
		if err := json.Unmarshal([]byte(text), &row); err != nil {
			t.Fatalf("invalid task JSON %q: %v", text, err)
		}
		brief, ok := row["brief"]
		if !ok {
			t.Fatal("missing brief field")
		}
		if id == "b" {
			if string(brief) != "null" {
				t.Fatalf("absent brief = %s", brief)
			}
			continue
		}
		var got map[string]string
		if err := json.Unmarshal(brief, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("brief = %v; want %v", got, want)
		}
	}
	var snapshot consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, task := range snapshot.Tasks {
		if _, ok := task["brief"]; ok {
			t.Fatal("brief leaked into snapshot")
		}
	}
}
