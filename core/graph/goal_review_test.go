package graph

import (
	"reflect"
	"testing"
)

func TestWithGoalReviewSkipsReservedGoals(t *testing.T) {
	t.Parallel()
	for _, goal := range []string{"theora-compare-x", "theora-briefer", "ordinary"} {
		t.Run(goal, func(t *testing.T) {
			tasks := []Task{{GoalID: goal, ID: "a", Status: Pending, Touches: []string{"core/a"}}, {GoalID: goal, ID: "b", Status: Pending, Touches: []string{"core/b"}}}
			edges := []Edge{{GoalID: goal, From: "a", To: "b"}}
			before := append([]Task(nil), tasks...)
			got, links := WithGoalReview(tasks, edges)
			if !reflect.DeepEqual(tasks, before) {
				t.Fatal("mutated input")
			}
			if goal != "ordinary" {
				if !reflect.DeepEqual(got, tasks) || !reflect.DeepEqual(links, edges) {
					t.Fatal(got, links)
				}
				return
			}
			if len(got) != 3 || got[2].ID != "goal-review" || got[2].GoalID != goal {
				t.Fatal(got)
			}
			want := append(append([]Edge(nil), edges...), Edge{GoalID: goal, From: "a", To: "goal-review"}, Edge{GoalID: goal, From: "b", To: "goal-review"})
			if !reflect.DeepEqual(links, want) {
				t.Fatal(links)
			}
		})
	}
}
