package graph

import (
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func TestValidateReportsCyclePath(t *testing.T) {
	tasks := []Task{{GoalID: "g", ID: "a"}, {GoalID: "g", ID: "b"}, {GoalID: "g", ID: "c"}}
	edges := []Edge{{"g", "g", "a", "b"}, {"g", "g", "b", "c"}, {"g", "g", "c", "a"}}
	err := Validate(tasks, edges)
	var se *SpecError
	if !errors.As(err, &se) || se.Rule != "cycle" || !strings.Contains(err.Error(), "g/a -> g/b -> g/c -> g/a") {
		t.Fatalf("cycle path missing: %v", err)
	}
}

func TestValidateRejectsBrokenGraphs(t *testing.T) {
	a := Task{GoalID: "g", ID: "a"}
	for _, tc := range []struct {
		name, rule string
		tasks      []Task
		edges      []Edge
	}{
		{"duplicate", "duplicate_task", []Task{a, a}, nil},
		{"from", "missing_dependency", []Task{a}, []Edge{{"g", "g", "b", "a"}}},
		{"to", "missing_dependency", []Task{a}, []Edge{{"g", "g", "a", "b"}}},
		{"cross goal", "missing_dependency", []Task{a, {GoalID: "h", ID: "b"}}, []Edge{{"g", "g", "a", "b"}}},
		{"self", "self_dependency", []Task{a}, []Edge{{"g", "g", "a", "a"}}},
		{"edge duplicate", "duplicate_edge", []Task{a, {GoalID: "g", ID: "b"}}, []Edge{{"g", "g", "a", "b"}, {"g", "g", "a", "b"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var se *SpecError
			if err := Validate(tc.tasks, tc.edges); !errors.As(err, &se) || se.Rule != tc.rule {
				t.Fatalf("want %s, got %v", tc.rule, err)
			}
		})
	}
	if err := Validate([]Task{a, {GoalID: "h", ID: "a"}}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestReadyOrderIsDeterministic(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Status: Pending}, {GoalID: "g", ID: "b", Status: ReadyStatus},
		{GoalID: "g", ID: "z", Status: Pending}, {GoalID: "g", ID: "d", Status: Done},
		{GoalID: "g", ID: "e", Status: Done}, {GoalID: "g", ID: "waiting", Status: Pending},
		{GoalID: "g", ID: "blocked", Status: Blocked}, {GoalID: "g", ID: "running", Status: Running},
		{GoalID: "h", ID: "z", Status: Pending},
	}
	edges := []Edge{{"g", "g", "d", "a"}, {"g", "g", "e", "a"}, {"g", "g", "d", "b"}, {"g", "g", "blocked", "waiting"}}
	want := []TaskRef{{GoalID: "g", ID: "z"}, {GoalID: "h", ID: "z"}, {GoalID: "g", ID: "b"}, {GoalID: "g", ID: "a"}}
	rng := rand.New(rand.NewSource(42))
	for range 50 {
		rng.Shuffle(len(tasks), func(i, j int) { tasks[i], tasks[j] = tasks[j], tasks[i] })
		rng.Shuffle(len(edges), func(i, j int) { edges[i], edges[j] = edges[j], edges[i] })
		if got := Ready(tasks, edges); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v; want %+v", got, want)
		}
	}
}

func TestStartableExcludesOverlappingTouches(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b []string
		want bool
	}{
		{"prefix", []string{"core/"}, []string{"core/graph/a.go"}, true},
		{"normalized", []string{`CORE\Graph\`}, []string{"core/graph/a.go"}, true},
		{"dot", []string{"core/./graph/"}, []string{"core/graph/a.go"}, true},
		{"literal prefix", []string{"core/graph"}, []string{"core/graphics"}, true},
		{"separate", []string{"core/graph/"}, []string{"core/store/"}, false},
		{"all", nil, []string{"core/"}, true},
		{"root", []string{"."}, []string{"core/"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if TouchesOverlap(tc.a, tc.b) != tc.want || TouchesOverlap(tc.b, tc.a) != tc.want {
				t.Fatal("wrong overlap")
			}
		})
	}
	ready := []TaskRef{{GoalID: "g", ID: "a", Touches: []string{"core/"}}, {GoalID: "g", ID: "b", Touches: []string{"docs/"}}, {GoalID: "g", ID: "c", Touches: []string{"docs/core/"}}, {GoalID: "g", ID: "all"}}
	running := []Task{{GoalID: "g", ID: "r", Touches: []string{`CORE\graph\`}}}
	if got := Startable(ready, running, nil); !reflect.DeepEqual(got, ready[1:2]) {
		t.Fatalf("got %+v", got)
	}
	if got := Startable(ready[3:], nil, nil); !reflect.DeepEqual(got, ready[3:]) {
		t.Fatalf("got %+v", got)
	}
	if got := Startable(ready, []Task{{ID: "all"}}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := Startable(append(ready[3:4:4], ready[:3]...), nil, nil); len(got) != 1 || got[0].ID != "all" {
		t.Fatalf("got %+v", got)
	}
}

func TestWithGoalReview(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Touches: []string{"./src/a/"}, Allowed: []string{"src/a/"}},
		{GoalID: "g", ID: "b", Touches: []string{"src/b/"}, Allowed: []string{"src/b/"}},
	}
	edges := []Edge{{GoalID: "g", From: "a", To: "b"}}
	out, links := WithGoalReview(tasks, edges)
	if len(out) != 3 || len(links) != 3 || len(tasks) != 2 || len(edges) != 1 {
		t.Fatalf("input mutation or missing review: %+v %+v", out, links)
	}
	review := out[2]
	if review.ID != "goal-review" || review.Status != Pending || !reflect.DeepEqual(review.Touches, []string{"src/a/", "src/b/"}) || !reflect.DeepEqual(review.Allowed, review.Touches) {
		t.Fatalf("review: %+v", review)
	}
	if err := Validate(out, links); err != nil {
		t.Fatal(err)
	}
	again, againEdges := WithGoalReview(out, links)
	if !reflect.DeepEqual(again, out) || !reflect.DeepEqual(againEdges, links) {
		t.Fatal("explicit review must be unchanged")
	}
	single, singleEdges := WithGoalReview(tasks[:1], nil)
	if !reflect.DeepEqual(single, tasks[:1]) || len(singleEdges) != 0 {
		t.Fatal("single Task must not get a review")
	}
}

func TestGoalStatus(t *testing.T) {
	for _, tc := range []struct {
		tasks []Task
		want  string
	}{
		{nil, "done"}, {[]Task{{Status: Done}}, "done"}, {[]Task{{Status: Done}, {Status: Blocked}}, "blocked"},
		{[]Task{{Status: Running}, {Status: Blocked}}, "blocked"}, {[]Task{{Status: Done}, {Status: Pending}}, "open"},
	} {
		if got := GoalStatus(tc.tasks); got != tc.want {
			t.Fatalf("got %s; want %s", got, tc.want)
		}
	}
}
