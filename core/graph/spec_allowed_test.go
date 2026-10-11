package graph

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestGoalSpecAllowedCoversTouches(t *testing.T) {
	cases := []struct {
		name     string
		allowed  any
		touches  []string
		rule, at string
	}{
		{"empty", []string{}, []string{"any/path"}, "", ""},
		{"normalized", []string{`CORE\Graph\`, "docs/"}, []string{"core/./graph/spec.go", "docs/x"}, "", ""},
		{"literal prefix", []string{"core/graph"}, []string{"core/graphics/x"}, "", ""},
		{"outside", []string{"core/graph/"}, []string{"core/graph/a.go", "core/store/b.go"}, "touches_outside_allowed", "touches[1]"},
		{"reverse overlap", []string{"core/graph/spec.go"}, []string{"core/graph/"}, "touches_outside_allowed", "touches[0]"},
		{"absolute", []string{"/root"}, []string{"a"}, "allowed_path", "allowed[0]"},
		{"parent", []string{`core\..\x`}, []string{"a"}, "allowed_path", "allowed[0]"},
		{"empty path", []string{""}, []string{"a"}, "allowed_path", "allowed[0]"},
		{"null", nil, []string{"a"}, "json_type", "allowed"},
		{"type", "core/", []string{"a"}, "json_type", "allowed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"id": "g", "title": "goal", "spec": "spec", "tasks": []any{map[string]any{"id": "t", "title": "task", "spec": "spec", "touches": c.touches, "allowed": c.allowed}}})
			if err != nil {
				t.Fatal(err)
			}
			_, tasks, _, err := ParseGoalSpec(data)
			if c.rule == "" {
				if err != nil || !tasks[0].AllowedSet {
					t.Fatalf("tasks=%+v err=%v", tasks, err)
				}
				return
			}
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != c.rule || se.Path != "$.tasks[0]."+c.at {
				t.Fatalf("error=%v", err)
			}
		})
	}
	for _, n := range []int{100, 101} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			allowed := make([]string, n)
			for i := range allowed {
				allowed[i] = "core/"
			}
			data, err := json.Marshal(map[string]any{"id": "g", "title": "goal", "spec": "s", "tasks": []any{map[string]any{"id": "t", "title": "task", "spec": "s", "touches": []string{"core/x"}, "allowed": allowed}}})
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, err = ParseGoalSpec(data)
			if n == 100 && err != nil {
				t.Fatal(err)
			}
			if n == 101 {
				var se *SpecError
				if !errors.As(err, &se) || se.Rule != "allowed_count" {
					t.Fatalf("error=%v", err)
				}
			}
		})
	}
}
