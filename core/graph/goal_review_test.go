package graph

import (
	"reflect"
	"testing"
)

func TestWithGoalReviewAvoidsCollision(t *testing.T) {
	t.Parallel()
	colliding := []Task{
		{GoalID: "G-1", ID: "1", Touches: []string{"src/a/"}},
		{GoalID: "G-1", ID: "T-2", Touches: []string{"src/b/"}},
		{GoalID: "G-1", ID: "4", Touches: []string{"src/c/"}},
	}
	out, links := WithGoalReview(Goal{ID: "G-1"}, colliding, nil, "Goal 전체 리뷰")
	if len(out) != 4 || !out[3].GoalReview || out[3].ID != "5" {
		t.Fatalf("colliding review: %+v", out)
	}
	wantLinks := []Edge{
		{GoalID: "G-1", FromGoal: "G-1", From: "1", To: "5"},
		{GoalID: "G-1", FromGoal: "G-1", From: "T-2", To: "5"},
		{GoalID: "G-1", FromGoal: "G-1", From: "4", To: "5"},
	}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Fatalf("colliding links = %+v, want %+v", links, wantLinks)
	}
	if err := Validate(out, links); err != nil {
		t.Fatalf("colliding review DAG invalid: %v", err)
	}
	if repeatOut, repeatLinks := WithGoalReview(Goal{ID: "G-1"}, out, links, "Goal 전체 리뷰"); !reflect.DeepEqual(repeatOut, out) || !reflect.DeepEqual(repeatLinks, links) {
		t.Fatal("existing GoalReview must not duplicate")
	}
}
