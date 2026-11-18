package graph

import (
	"reflect"
	"testing"
)

func checkStartableIgnoresSharedPaths(t *testing.T) {
	ready := []TaskRef{
		{GoalID: "g", ID: "a", Touches: []string{"core/graph/", "docs/core/DESIGN.md"}},
		{GoalID: "g", ID: "b", Touches: []string{"core/engine/", "docs/core/DESIGN.md"}},
	}
	shared := []string{"docs/", "theora.budget.json"}
	if got := Startable(ready, nil, shared); !reflect.DeepEqual(got, ready) {
		t.Fatal(got)
	}
	running := []Task{{GoalID: "g", ID: "a", Touches: ready[0].Touches}}
	if got := Startable(ready, running, shared); !reflect.DeepEqual(got, ready[1:]) {
		t.Fatal(got)
	}
	if got := Startable(ready, nil, nil); !reflect.DeepEqual(got, ready[:1]) {
		t.Fatal("without shared paths", got)
	}
	ready[1].Touches = []string{"CORE\\GRAPH\\spec.go", "docs/core/DESIGN.md"}
	if got := Startable(ready, nil, shared); !reflect.DeepEqual(got, ready[:1]) {
		t.Fatal("code overlap", got)
	}

	ready[1].Touches = []string{"."}
	if got := Startable(ready, nil, shared); len(got) != 1 {
		t.Fatal("broad declaration", got)
	}
	for _, tc := range []struct {
		name, shared, touch, other string
		want                       bool
	}{
		{"shared child", "core/shared/", "core/shared/x.go", "core/shared/x.go", false},
		{"private parent", "core/shared/", "core/", "core/private/x.go", true},
		{"shared name boundary", "core/shared", "core/sharedx/a.go", "core/sharedx/a.go", true},
		{"shared directory itself", "core/shared/", "core/shared", "core/shared/x.go", false},
		{"shared root", ".", "core/x.go", "core/x.go", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, shared := []string{tc.touch}, []string{tc.other}, []string{tc.shared}
			if TouchesBlock(a, b, shared) != tc.want || TouchesBlock(b, a, shared) != tc.want {
				t.Fatal("wrong shared-path blocking")
			}
		})
	}
}

func checkStartableBlocksClaims(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		touches, claims, waiting []string
		shared                   []string
		blocked                  bool
	}{
		{"claim only overlap", []string{"a/"}, []string{"p/"}, []string{"p/x"}, nil, true},
		{"declaration still blocks", []string{"a/"}, []string{"p/"}, []string{"a/x"}, nil, true},
		{"separate", []string{"a/"}, []string{"p/"}, []string{"b/x"}, nil, false},
		{"empty declaration global", nil, []string{"p/"}, []string{"b/x"}, nil, true},
		{"shared claim", []string{"a/"}, []string{"p/"}, []string{"p/x"}, []string{"p/"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			running := Task{GoalID: "g", ID: "owner", Status: Running, Touches: tc.touches, Claims: tc.claims}
			ready := Ready([]Task{{GoalID: "g", ID: "waiting", Status: ReadyStatus, Touches: tc.waiting}}, nil)
			if got := Startable(ready, []Task{running}, tc.shared); (len(got) == 0) != tc.blocked {
				t.Fatalf("Startable=%+v, blocked=%v", got, tc.blocked)
			}
			want := map[string][]string{}
			if tc.blocked {
				want["g/waiting"] = []string{"g/owner"}
			}
			if got := TouchWaits(ready, []TaskRef{taskRef(running)}, tc.shared); !reflect.DeepEqual(got, want) {
				t.Fatalf("TouchWaits=%v, want %v", got, want)
			}
			// The candidate side also retains claims when Ready builds its reference.
			running.Status = ReadyStatus
			if got := Startable(Ready([]Task{running}, nil), []Task{{GoalID: "g", ID: "other", Touches: tc.waiting}}, tc.shared); (len(got) == 0) != tc.blocked {
				t.Fatalf("candidate claims: %+v, blocked=%v", got, tc.blocked)
			}
		})
	}
}
