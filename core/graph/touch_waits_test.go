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
		{"prefix", []TaskRef{{"x", "x1", []string{"core/a.go"}}}, []TaskRef{{"y", "y1", []string{"core/"}}}, nil, map[string][]string{"x/x1": {"y/y1"}}},
		{"shared", []TaskRef{{"x", "x2", []string{"docs/b.md"}}}, []TaskRef{{"y", "y2", []string{"docs/b.md"}}}, []string{"docs/"}, map[string][]string{}},
		{"all blockers", []TaskRef{{"b", "B", []string{"a"}}}, []TaskRef{{"a", "A", []string{"a"}}, {"c", "C", []string{"a/b"}}}, nil, map[string][]string{"b/B": {"a/A", "c/C"}}},
		{"same identity", []TaskRef{{"x", "x1", nil}}, []TaskRef{{"x", "x1", nil}, {"y", "x1", nil}}, nil, map[string][]string{"x/x1": {"y/x1"}}},
		{"no overlap", []TaskRef{{"x", "x1", []string{"a"}}}, []TaskRef{{"y", "y1", []string{"b"}}}, nil, map[string][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := TouchWaits(tc.waiting, tc.active, tc.shared); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
