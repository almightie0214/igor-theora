package graph

import (
	"reflect"
	"testing"
)

func TestWithGoalReviewAvoidsCollision(t *testing.T) {
	t.Parallel()
	colliding := []Task{
		{GoalID: "g", ID: "work", Touches: []string{"src/a/"}},
		{GoalID: "g", ID: "goal-review", Touches: []string{"src/b/"}},
		{GoalID: "g", ID: "goal-review-2", Touches: []string{"src/c/"}},
	}
	out, links := WithGoalReview(Goal{ID: "g"}, colliding, nil, "Goal 전체 리뷰")
	if len(out) != 4 || !out[3].GoalReview || out[3].ID != "goal-review-3" {
		t.Fatalf("colliding review: %+v", out)
	}
	wantLinks := []Edge{
		{GoalID: "g", From: "work", To: "goal-review-3"},
		{GoalID: "g", From: "goal-review", To: "goal-review-3"},
		{GoalID: "g", From: "goal-review-2", To: "goal-review-3"},
	}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Fatalf("colliding links = %+v, want %+v", links, wantLinks)
	}
	if err := Validate(out, links); err != nil {
		t.Fatalf("colliding review DAG invalid: %v", err)
	}
	if repeatOut, repeatLinks := WithGoalReview(Goal{ID: "g"}, out, links, "Goal 전체 리뷰"); !reflect.DeepEqual(repeatOut, out) || !reflect.DeepEqual(repeatLinks, links) {
		t.Fatal("existing GoalReview with fallback ID must not duplicate")
	}
}
