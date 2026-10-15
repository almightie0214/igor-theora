package graph

import (
	"errors"
	"reflect"
	"testing"
)

func TestExecutionScope(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "root", Status: ReadyStatus, Touches: []string{"a"}},
		{GoalID: "b", ID: "middle", Status: Pending},
		{GoalID: "b", ID: "last", Status: Pending},
		{GoalID: "b", ID: "finished", Status: Done},
		{GoalID: "b", ID: "closed", Status: Blocked, BlockedReason: "closed: withdrawn"},
	}
	edges := []Edge{{GoalID: "b", FromGoal: "a", From: "root", To: "middle"}, {GoalID: "b", From: "middle", To: "last"}}
	for _, test := range []struct {
		scope, target string
		start         bool
		want          []TaskRef
	}{
		{"task", "b/last", true, []TaskRef{{GoalID: "a", ID: "root", Touches: []string{"a"}}, {GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"task", "b/last", false, []TaskRef{{GoalID: "b", ID: "last"}}},
		{"goal", "b", false, []TaskRef{{GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"goal", "b", true, []TaskRef{{GoalID: "a", ID: "root", Touches: []string{"a"}}, {GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"task", "b/finished", true, nil},
	} {
		got, err := ExecutionScope(tasks, edges, test.scope, test.target, test.start)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("%+v: got %+v, %v", test, got, err)
		}
	}
	got, err := ExecutionScope(tasks, edges, "project", "", true)
	if err != nil {
		t.Fatal(err)
	}
	got[0].Touches[0] = "changed"
	if tasks[0].Touches[0] != "a" {
		t.Fatal("scope aliases task paths")
	}
	// A completed prerequisite is a closure boundary, not a reason to start
	// its unfinished ancestors again. Cycles in malformed input cannot loop.
	tasks[1].Status = Done
	edges = append(edges, Edge{GoalID: "a", FromGoal: "b", From: "last", To: "root"})
	got, err = ExecutionScope(tasks, edges, "task", "b/last", true)
	if err != nil || len(got) != 1 || got[0].ID != "last" {
		t.Fatalf("completed boundary: %+v, %v", got, err)
	}
}

func TestExecutionScopeInvalid(t *testing.T) {
	for _, test := range []struct{ scope, target string }{
		{"", ""}, {"project", "g"}, {"goal", "g/a"}, {"goal", ""}, {"task", "g"}, {"task", "g/a/b"}, {"task", "g/"},
	} {
		if _, err := ExecutionScope(nil, nil, test.scope, test.target, true); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	if _, err := ExecutionScope(nil, nil, "goal", "missing", true); !errors.Is(err, ErrExecutionTargetUnknown) {
		t.Fatalf("missing target: %v", err)
	}
}

func TestExecutionCandidates(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "ready", Status: ReadyStatus, Seq: 1},
		{GoalID: "g", ID: "paused", Status: Paused, Attempt: 2, Seq: 2},
		{GoalID: "g", ID: "blocked", Status: Blocked, BlockedReason: "needs_input: answer", Seq: 3},
		{GoalID: "g", ID: "pending", Status: Pending, Seq: 4},
		{GoalID: "g", ID: "running", Status: Running, Seq: 5},
		{GoalID: "g", ID: "done", Status: Done, Seq: 6},
		{GoalID: "g", ID: "unselected", Status: Paused, Seq: 7},
	}
	selected, err := ExecutionScope(tasks[:6], nil, "project", "", true)
	if err != nil {
		t.Fatal(err)
	}
	edges := []Edge{{GoalID: "g", From: "ready", To: "pending"}}
	got := ExecutionCandidates(tasks, edges, selected)
	want := []TaskRef{{GoalID: "g", ID: "ready"}, {GoalID: "g", ID: "paused"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates: %+v", got)
	}
	if tasks[1].Status != Paused || tasks[1].Attempt != 2 || tasks[2].BlockedReason != "needs_input: answer" {
		t.Fatal("candidate calculation changed lifecycle fields")
	}
	tasks[0].Status = Done
	got = ExecutionCandidates(tasks, edges, selected)
	want = []TaskRef{{GoalID: "g", ID: "paused"}, {GoalID: "g", ID: "pending"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after prerequisite: %+v", got)
	}
}
