package graph

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func specJSON(t *testing.T, change func(map[string]any, map[string]any)) []byte {
	task := map[string]any{"id": "a", "title": "A", "spec": "task", "touches": []string{"core/"}}
	goal := map[string]any{"id": "g", "title": "G", "spec": "goal", "tasks": []any{task}}
	change(goal, task)
	data, err := json.Marshal(goal)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseGoalSpecRejectsEachRule(t *testing.T) {
	cases := []struct {
		name, rule, path string
		change           func(map[string]any, map[string]any)
	}{
		{"goal id", "id", "$.id", func(g, _ map[string]any) { g["id"] = "Bad" }},
		{"task id", "id", "$.tasks[0].id", func(_, a map[string]any) { a["id"] = strings.Repeat("a", 41) }},
		{"missing id", "id", "$.tasks[0].id", func(_, a map[string]any) { delete(a, "id") }},
		{"duplicate id", "duplicate_task", "$.tasks[1].id", func(g, a map[string]any) { g["tasks"] = []any{a, a} }},
		{"missing dep", "missing_dependency", "$.tasks[0].deps[0]", func(_, a map[string]any) { a["deps"] = []string{"absent"} }},
		{"self dep", "self_dependency", "$.tasks[0].deps[0]", func(_, a map[string]any) { a["deps"] = []string{"a"} }},
		{"duplicate dep", "duplicate_edge", "$.tasks[1].deps[1]", func(g, a map[string]any) {
			g["tasks"] = []any{a, map[string]any{"id": "b", "title": "B", "spec": "b", "touches": []string{"core/"}, "deps": []string{"a", "a"}}}
		}},
		{"cycle", "cycle", "$.tasks", func(g, a map[string]any) {
			a["deps"] = []string{"c"}
			g["tasks"] = []any{a, map[string]any{"id": "b", "title": "B", "spec": "b", "touches": []string{"core/"}, "deps": []string{"a"}}, map[string]any{"id": "c", "title": "C", "spec": "c", "touches": []string{"core/"}, "deps": []string{"b"}}}
		}},
		{"empty title", "title", "$.title", func(g, _ map[string]any) { g["title"] = "" }},
		{"long title", "title", "$.tasks[0].title", func(_, a map[string]any) { a["title"] = strings.Repeat("가", 201) }},
		{"empty spec", "spec", "$.tasks[0].spec", func(_, a map[string]any) { a["spec"] = "" }},
		{"large spec", "spec", "$.spec", func(g, _ map[string]any) { g["spec"] = strings.Repeat("a", 65537) }},
		{"unknown goal key", "unknown_key", "$.extra", func(g, _ map[string]any) { g["extra"] = 1 }},
		{"unknown task key", "unknown_key", "$.tasks[0].extra", func(_, a map[string]any) { a["extra"] = 1 }},
		{"absolute", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{"/tmp"} }},
		{"drive", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`C:\tmp`} }},
		{"drive relative", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`C:tmp`} }},
		{"unc", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`\\server\share`} }},
		{"parent", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`core\..\other`} }},
		{"empty path", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{""} }},
		{"51 paths", "touches_count", "$.tasks[0].touches", func(_, a map[string]any) { a["touches"] = strings.Fields(strings.Repeat("core/ ", 51)) }},
		{"wrong type", "json_type", "$.tasks[0].deps", func(_, a map[string]any) { a["deps"] = 1 }},
		{"null text", "json_type", "$.title", func(g, _ map[string]any) { g["title"] = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, tasks, edges, err := ParseGoalSpec(specJSON(t, tc.change))
			var se *SpecError
			if !errors.As(err, &se) {
				t.Fatalf("want SpecError, got %v", err)
			}
			if se.Rule != tc.rule || se.Path != tc.path {
				t.Fatalf("got %+v; want %s at %s", se, tc.rule, tc.path)
			}
			if g != (Goal{}) || tasks != nil || edges != nil {
				t.Fatal("error returned partial graph")
			}
		})
	}
}

func TestParseGoalSpecRejectsSelfDependency(t *testing.T) {
	data := specJSON(t, func(_, task map[string]any) {
		task["deps"] = []string{"a"}
	})
	goal, tasks, edges, err := ParseGoalSpec(data)
	var se *SpecError
	if !errors.As(err, &se) {
		t.Fatalf("want SpecError for self dependency, got %v", err)
	}
	if se.Rule != "self_dependency" || se.Path != "$.tasks[0].deps[0]" {
		t.Fatalf("got %+v; want self_dependency at $.tasks[0].deps[0]", se)
	}
	if goal != (Goal{}) || tasks != nil || edges != nil {
		t.Fatal("self dependency returned partial graph")
	}
}

func TestParseGoalSpecBoundaries(t *testing.T) {
	data := specJSON(t, func(g, a map[string]any) {
		g["id"] = strings.Repeat("g", 40)
		g["title"] = strings.Repeat("가", 40)
		a["title"] = strings.Repeat("가", 200)
		g["spec"] = strings.Repeat("a", 65536)
		a["touches"] = strings.Fields(strings.Repeat("core/ ", 50))
		g["tasks"] = []any{a, map[string]any{"id": "b", "title": "B", "spec": "b", "touches": []string{"core/"}, "deps": []string{"a"}}}
	})
	g, tasks, edges, err := ParseGoalSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].Status != ReadyStatus || tasks[1].Status != Pending {
		t.Fatalf("tasks: %+v", tasks)
	}
	if tasks[0].GoalID != g.ID || tasks[0].Attempt != 0 || len(tasks[0].Touches) != 50 {
		t.Fatalf("task: %+v", tasks[0])
	}
	if !reflect.DeepEqual(edges, []Edge{{GoalID: g.ID, FromGoal: g.ID, From: "a", To: "b"}}) {
		t.Fatalf("edges: %+v", edges)
	}
}

func TestParseGoalSpecRejectsMalformedJSON(t *testing.T) {
	for _, input := range []string{`null`, `[]`, `{`, `{} {}`, `{"id":"g","id":"h"}`, `{"id":"g","title":"G","spec":"s","tasks":[null]}`} {
		_, _, _, err := ParseGoalSpec([]byte(input))
		var se *SpecError
		if !errors.As(err, &se) {
			t.Errorf("%s: want SpecError, got %v", input, err)
		}
	}
}
