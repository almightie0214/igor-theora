package graph

import (
	"reflect"
	"testing"
)

func TestLiveScope(t *testing.T) {
	t.Parallel()
	tasks := []Task{
		{GoalID: "a", ID: "ready", Seq: 1, Status: ReadyStatus},
		{GoalID: "a", ID: "run", Seq: 2, Status: Running, Touches: []string{"run"}},
		{GoalID: "b", ID: "wait", Seq: 3, Status: Pending},
	}
	edges := []Edge{{GoalID: "b", FromGoal: "a", From: "ready", To: "wait"}}
	scope := UpTo(tasks, edges, 3)
	got := LiveScope(scope, tasks, map[string]bool{"a": true})
	want := []TaskRef{{GoalID: "a", ID: "run", Touches: []string{"run"}}, {GoalID: "b", ID: "wait"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	got[0].Touches[0] = "changed"
	if scope[1].Touches[0] != "run" || tasks[1].Touches[0] != "run" {
		t.Fatal("live touches alias input")
	}
	if got := LiveScope(scope, tasks, nil); !reflect.DeepEqual(got, scope) {
		t.Fatal(got, scope)
	}
	if got := LiveScope(nil, tasks, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestUpTo(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Seq: 1, Status: Pending, Touches: []string{"a"}},
		{GoalID: "g", ID: "b", Seq: 2, Status: ReadyStatus},
		{GoalID: "g", ID: "c", Seq: 3, Status: Running},
	}
	want := []TaskRef{{GoalID: "g", ID: "a", Touches: []string{"a"}}, {GoalID: "g", ID: "b"}}
	got := UpTo(tasks, nil, 2)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("independent boundary: got %+v, want %+v", got, want)
	}
	got[0].Touches[0] = "changed"
	if tasks[0].Touches[0] != "a" {
		t.Fatal("result touches alias input")
	}
	t.Run("predecessors", testUpToPredecessors)
	t.Run("ended", testUpToEnded)
}

func testUpToPredecessors(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Seq: 1, Status: Pending},
		{GoalID: "g", ID: "b", Seq: 2, Status: Running},
		{GoalID: "g", ID: "c", Seq: 3, Status: ReadyStatus},
		{GoalID: "other", ID: "a", Seq: 4, Status: Blocked, BlockedReason: "needs input"},
		{GoalID: "g", ID: "d", Seq: 5, Status: Pending},
	}
	edges := []Edge{
		{GoalID: "g", From: "c", To: "a"}, // Omitted FromGoal means g.
		{GoalID: "g", FromGoal: "g", From: "c", To: "b"},
		{GoalID: "g", FromGoal: "other", From: "a", To: "c"},
		{GoalID: "other", FromGoal: "g", From: "b", To: "a"}, // A cycle still terminates.
	}
	want := []TaskRef{{GoalID: "g", ID: "a"}, {GoalID: "g", ID: "b"}, {GoalID: "g", ID: "c"}, {GoalID: "other", ID: "a"}}
	if got := UpTo(tasks, edges, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("transitive and shared predecessors: got %+v, want %+v", got, want)
	}
}

func testUpToEnded(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Seq: 1, Status: Done},
		{GoalID: "g", ID: "b", Seq: 2, Status: Blocked, BlockedReason: "closed: replaced"},
		{GoalID: "g", ID: "c", Seq: 3, Status: Pending},
		{GoalID: "g", ID: "d", Seq: 4, Status: Done},
		{GoalID: "other", ID: "c", Seq: 5, Status: Blocked, BlockedReason: "closed: replaced"},
		{GoalID: "g", ID: "e", Seq: 6, Status: Running, BlockedReason: "closed: old"},
	}
	edges := []Edge{
		{GoalID: "g", From: "d", To: "c"},
		{GoalID: "g", FromGoal: "other", From: "c", To: "c"},
		{GoalID: "g", From: "e", To: "c"},
		{GoalID: "g", From: "e", To: "c"},
	}
	want := []TaskRef{{GoalID: "g", ID: "c"}, {GoalID: "g", ID: "e"}}
	if got := UpTo(tasks, edges, 3); !reflect.DeepEqual(got, want) {
		t.Fatalf("ended tasks and predecessors: got %+v, want %+v", got, want)
	}
	if got := UpTo(tasks, edges, 2); len(got) != 0 {
		t.Fatalf("ended boundary has scope: %+v", got)
	}
}
