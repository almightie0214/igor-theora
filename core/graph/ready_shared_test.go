package graph

import (
	"reflect"
	"testing"
)

func TestStartableIgnoresSharedPaths(t *testing.T) {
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
	// A broader declaration must not be discarded just because it contains docs.
	ready[1].Touches = []string{"."}
	if got := Startable(ready, nil, shared); len(got) != 1 {
		t.Fatal("broad declaration", got)
	}
}

func TestStartableAllSharedNeverBlocks(t *testing.T) {
	shared := []string{"docs/", "theora.budget.json"}
	a := TaskRef{GoalID: "g", ID: "a", Touches: []string{"DOCS\\core\\DESIGN.md", "theora.budget.json"}}
	b := TaskRef{GoalID: "g", ID: "b", Touches: []string{"docs/core/", "core/graph/"}}
	c := TaskRef{GoalID: "g", ID: "c", Touches: []string{"docs/"}}
	for _, ready := range [][]TaskRef{{a, b, c}, {b, a, c}} {
		if got := Startable(ready, nil, shared); !reflect.DeepEqual(got, ready) {
			t.Fatal(got)
		}
		first := ready[0]
		running := []Task{{GoalID: first.GoalID, ID: first.ID, Touches: first.Touches}}
		if got := Startable(ready[1:], running, shared); !reflect.DeepEqual(got, ready[1:]) {
			t.Fatal(got)
		}
	}
}

func TestStartableStoredEmptyTouchesAlone(t *testing.T) {
	shared := []string{"docs/"}
	empty := TaskRef{GoalID: "g", ID: "empty"}
	allShared := TaskRef{GoalID: "g", ID: "docs", Touches: []string{"docs/"}}
	for _, ready := range [][]TaskRef{{empty, allShared}, {allShared, empty}} {
		if got := Startable(ready, nil, shared); !reflect.DeepEqual(got, ready[:1]) {
			t.Fatal("same admission", got)
		}
		first := ready[0]
		running := []Task{{GoalID: first.GoalID, ID: first.ID, Touches: first.Touches}}
		if got := Startable(ready[1:], running, shared); len(got) != 0 {
			t.Fatal("running", got)
		}
	}
}
