package graph

import (
	"reflect"
	"testing"
)

func TestTouchWaits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		waiting, active []TaskRef
		shared          []string
		want            map[string][]string
	}{
		{"prefix", []TaskRef{{GoalID: "x", ID: "x1", Touches: []string{"core/a.go"}}}, []TaskRef{{GoalID: "y", ID: "y1", Touches: []string{"core/"}}}, nil, map[string][]string{"x/x1": {"y/y1"}}},
		{"shared", []TaskRef{{GoalID: "x", ID: "x2", Touches: []string{"docs/b.md"}}}, []TaskRef{{GoalID: "y", ID: "y2", Touches: []string{"docs/b.md"}}}, []string{"docs/"}, map[string][]string{}},
		{"all blockers", []TaskRef{{GoalID: "b", ID: "B", Touches: []string{"a"}}}, []TaskRef{{GoalID: "a", ID: "A", Touches: []string{"a"}}, {GoalID: "c", ID: "C", Touches: []string{"a/b"}}}, nil, map[string][]string{"b/B": {"a/A", "c/C"}}},
		{"same identity", []TaskRef{{GoalID: "x", ID: "x1"}}, []TaskRef{{GoalID: "x", ID: "x1"}, {GoalID: "y", ID: "x1"}}, nil, map[string][]string{"x/x1": {"y/x1"}}},
		{"no overlap", []TaskRef{{GoalID: "x", ID: "x1", Touches: []string{"a"}}}, []TaskRef{{GoalID: "y", ID: "y1", Touches: []string{"b"}}}, nil, map[string][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := TouchWaits(tc.waiting, tc.active, tc.shared); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
