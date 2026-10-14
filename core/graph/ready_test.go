package graph

import (
	"reflect"
	"testing"
)

func TestIsolatedTasksSkipTouchBlocking(t *testing.T) {
	t.Parallel()
	tasks := []Task{
		{GoalID: "theora-compare-x", ID: "p1-a", Status: Pending, Compare: `{"pair":1}`, Touches: []string{"core/"}},
		{GoalID: "theora-compare-x", ID: "p1-b", Status: ReadyStatus, Compare: `{"pair":1}`, Touches: []string{"core/"}},
		{GoalID: "ordinary", ID: "t", Status: ReadyStatus, Touches: []string{"core/"}},
	}
	ready := Ready(tasks, nil)
	want := []TaskRef{
		{GoalID: "theora-compare-x", ID: "p1-a", Touches: []string{"core/"}, Isolated: true, Pair: "theora-compare-x#1"},
		{GoalID: "theora-compare-x", ID: "p1-b", Touches: []string{"core/"}, Isolated: true, Pair: "theora-compare-x#1"},
		{GoalID: "ordinary", ID: "t", Touches: []string{"core/"}},
	}
	if !reflect.DeepEqual(ready, want) {
		t.Fatal("Ready metadata", ready)
	}
	ready[0].Touches[0] = "changed"
	if tasks[0].Touches[0] != "core/" {
		t.Fatal("Ready aliases input")
	}
	ready = Ready(tasks, nil)
	if got := Startable(ready, nil, nil); !reflect.DeepEqual(got, ready) {
		t.Fatal("isolated arms blocked each other", got)
	}
	for _, tc := range []struct {
		name    string
		waiting []TaskRef
		running []Task
		want    []TaskRef
	}{
		{"ordinary running", ready[:2], []Task{{GoalID: "normal", ID: "active", Status: Running, Touches: []string{"core/"}}}, ready[:2]},
		{"isolated running", ready[2:], []Task{{GoalID: tasks[0].GoalID, ID: tasks[0].ID, Compare: tasks[0].Compare, Status: Running, Touches: tasks[0].Touches}}, ready[2:]},
		{"same task running", ready[:2], []Task{{GoalID: tasks[0].GoalID, ID: tasks[0].ID, Compare: tasks[0].Compare, Status: Running, Touches: tasks[0].Touches}}, ready[1:2]},
		{"ordinary overlap", ready[2:], []Task{{GoalID: "normal", ID: "active", Status: Running, Touches: []string{"core/"}}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Startable(tc.waiting, tc.running, nil); !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got)
			}
		})
	}
	// TouchWaits reports paths, not self-identity. Its existing self exclusion remains.
	if got := TouchWaits(ready, ready, nil); len(got) != 0 {
		t.Fatal("isolated touch waits", got)
	}
	active := []TaskRef{{GoalID: "normal", ID: "active", Touches: []string{"core/"}}}
	if got := TouchWaits(ready, active, nil); !reflect.DeepEqual(got, map[string][]string{"ordinary/t": {"normal/active"}}) {
		t.Fatal(got)
	}
	// Empty declarations also skip exclusion in both directions when isolated.
	if got := Startable([]TaskRef{{GoalID: "empty", ID: "e", Isolated: true}, ready[2]}, nil, nil); len(got) != 2 {
		t.Fatal(got)
	}
}
