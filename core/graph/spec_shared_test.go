package graph

import (
	"errors"
	"testing"
)

func TestGoalSpecRequiresTouches(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any, map[string]any)
	}{
		{"absent", func(_, task map[string]any) { delete(task, "touches") }},
		{"empty", func(_, task map[string]any) { task["touches"] = []string{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			goal, tasks, edges, err := ParseGoalSpec(specJSON(t, tc.change))
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != "touches_required" || se.Path != "$.tasks[0].touches" {
				t.Fatalf("error=%v", err)
			}
			if goal != (Goal{}) || tasks != nil || edges != nil {
				t.Fatal("partial graph")
			}
		})
	}
	_, _, _, err := ParseGoalSpec(specJSON(t, func(g, _ map[string]any) {
		g["tasks"] = append(g["tasks"].([]any), map[string]any{"id": "b", "title": "B", "spec": "b"})
	}))
	var se *SpecError
	if !errors.As(err, &se) || se.Rule != "touches_required" || se.Path != "$.tasks[1].touches" {
		t.Fatal(err)
	}
}
