package graph

import (
	"reflect"
	"testing"
)

func TestReadyWaitsForOtherGoalLanding(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "t1", Status: Done},
		{GoalID: "b", ID: "t1", Status: Pending},
	}
	edges := []Edge{{GoalID: "b", FromGoal: "a", From: "t1", To: "t1"}}
	for _, landed := range []map[string]bool{nil, {}, {"a": false}, {"b": true}} {
		if got := Ready(tasks, edges, landed); len(got) != 0 {
			t.Fatalf("unlanded source: flags=%v ready=%+v", landed, got)
		}
	}
	want := []TaskRef{{GoalID: "b", ID: "t1"}}
	if got := Ready(tasks, edges, map[string]bool{"a": true}); !reflect.DeepEqual(got, want) {
		t.Fatalf("landed source: ready=%+v want=%+v", got, want)
	}
	if tasks[1].Status != Pending {
		t.Fatal("Ready changed the input status")
	}
}

func TestReadyHoldsWholeGoalUntilLanding(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "t1", Status: Done},
		{GoalID: "c", ID: "t1", Status: Done},
		{GoalID: "b", ID: "dep", Status: Done},
		{GoalID: "b", ID: "pending", Status: Pending},
		{GoalID: "b", ID: "ready", Status: ReadyStatus},
		{GoalID: "b", ID: "local", Status: Pending},
		{GoalID: "b", ID: "closed", Status: Blocked},
		{GoalID: "b", ID: "active", Status: Running},
		{GoalID: "free", ID: "t1", Status: Pending},
	}
	// Even a completed task's cross-Goal edges hold its Goal's other tasks.
	edges := []Edge{
		{GoalID: "b", FromGoal: "a", From: "t1", To: "dep"},
		{GoalID: "b", FromGoal: "c", From: "t1", To: "dep"},
		{GoalID: "b", From: "dep", To: "local"},
	}
	for _, landed := range []map[string]bool{nil, {"a": true}, {"c": true}} {
		want := []TaskRef{{GoalID: "free", ID: "t1"}}
		if got := Ready(tasks, edges, landed); !reflect.DeepEqual(got, want) {
			t.Fatalf("partly landed: flags=%v ready=%+v want=%+v", landed, got, want)
		}
	}
	landed := map[string]bool{"a": true, "c": true}
	want := []TaskRef{{GoalID: "b", ID: "pending"}, {GoalID: "b", ID: "ready"}, {GoalID: "free", ID: "t1"}, {GoalID: "b", ID: "local"}}
	got := Ready(tasks, edges, landed)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("all landed: ready=%+v want=%+v", got, want)
	}
	if tasks[3].Status != Pending || tasks[4].Status != ReadyStatus || len(landed) != 2 {
		t.Fatal("Ready changed inputs")
	}
}

func TestGoalDisplayLandingLanded(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tasks  []Task
		status string
	}{
		{"empty", nil, "done"},
		{"all done", []Task{{Status: Done}, {Status: Done}}, "done"},
		{"pending", []Task{{Status: Done}, {Status: Pending}}, "open"},
		{"ready", []Task{{Status: ReadyStatus}}, "open"},
		{"running", []Task{{Status: Running}}, "open"},
		{"blocked", []Task{{Status: Done}, {Status: Blocked}}, "blocked"},
		{"closed", []Task{{Status: Done}, {Status: Blocked, BlockedReason: "closed: stopped"}}, "closed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, landed := range []bool{false, true} {
				want := tc.status
				if want == "done" {
					want = "landing"
					if landed {
						want = "landed"
					}
				}
				if got := GoalDisplay(tc.tasks, landed); got != want {
					t.Fatalf("landed=%t display=%s want=%s", landed, got, want)
				}
				if got := GoalStatus(tc.tasks); got != tc.status {
					t.Fatalf("GoalStatus changed: %s want=%s", got, tc.status)
				}
			}
		})
	}
}
