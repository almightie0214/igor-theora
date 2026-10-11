package graph

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestParseGoalSpecCrossGoalDeps(t *testing.T) {
	for _, tc := range []struct{ deps, rule, path string }{
		{`"other/t1"`, "", ""},
		{`"g/t1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"a/b/c"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"/t1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"other/"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"Other/t1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"other/t_1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"bad/id/again"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"other/t1","other/t1"`, "duplicate_edge", "$.tasks[0].deps[1]"},
	} {
		t.Run(tc.deps, func(t *testing.T) {
			data := fmt.Sprintf(`{"id":"g","title":"G","spec":"G","tasks":[{"id":"t2","title":"T","spec":"T","touches":["core/"],"deps":[%s]}]}`, tc.deps)
			_, _, edges, err := ParseGoalSpec([]byte(data))
			if tc.rule == "" {
				if err != nil || !reflect.DeepEqual(edges, []Edge{{"g", "other", "t1", "t2"}}) {
					t.Fatalf("edges=%+v, err=%v", edges, err)
				}
				return
			}
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != tc.rule || se.Path != tc.path {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestReadyWaitsForOtherGoal(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "t1", Status: ReadyStatus},
		{GoalID: "b", ID: "a", Status: Pending},
		{GoalID: "b", ID: "z", Status: Pending},
		{GoalID: "b", ID: "t1", Status: Done},
		{GoalID: "b", ID: "zero", Status: ReadyStatus},
	}
	edges := []Edge{{"b", "a", "t1", "a"}, {"b", "", "t1", "z"}}
	if err := Validate(tasks, edges); err != nil {
		t.Fatal(err)
	}
	landed := map[string]bool{"a": true}
	want := []TaskRef{{GoalID: "a", ID: "t1"}, {GoalID: "b", ID: "zero"}, {GoalID: "b", ID: "z"}}
	if got := Ready(tasks, edges, landed); !reflect.DeepEqual(got, want) {
		t.Fatalf("before: %+v", got)
	}
	tasks[0].Status = Done
	want = []TaskRef{{GoalID: "b", ID: "zero"}, {GoalID: "b", ID: "a"}, {GoalID: "b", ID: "z"}}
	if got := Ready(tasks, edges, landed); !reflect.DeepEqual(got, want) {
		t.Fatalf("after: %+v", got)
	}
	if err := Validate(tasks[1:], edges); err != nil {
		t.Fatal(err)
	}
	want = []TaskRef{{GoalID: "b", ID: "zero"}, {GoalID: "b", ID: "z"}}
	if got := Ready(tasks[1:], edges, landed); !reflect.DeepEqual(got, want) {
		t.Fatalf("absent: %+v", got)
	}
	duplicate := []Edge{{"b", "", "t1", "z"}, {"b", "b", "t1", "z"}}
	var se *SpecError
	if err := Validate(tasks, duplicate); !errors.As(err, &se) || se.Rule != "duplicate_edge" {
		t.Fatalf("empty source duplicate: %v", err)
	}
	if err := Validate(tasks, []Edge{{"b", "a", "t1", "absent"}}); !errors.As(err, &se) || se.Rule != "missing_dependency" {
		t.Fatalf("missing destination: %v", err)
	}
}
