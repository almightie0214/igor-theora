package graph

import (
	"errors"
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

func TestParseDraftGoalSpecOmittedRegistered(t *testing.T) {
	t.Parallel()
	partial := []byte(`{"id":"G-1","title":"목표","spec":"s","tasks":[{"title":"추가 작업","spec":"s","touches":["b.go"],"deps":["T-1"]}]}`)
	goal, tasks, edges, err := ParseDraftGoalSpec(partial)
	if err != nil {
		t.Fatalf("ParseDraftGoalSpec partial: %v", err)
	}
	wantEdge := Edge{GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "1"}
	if goal.ID != "G-1" || len(tasks) != 1 || tasks[0].ID != "1" || !reflect.DeepEqual(edges, []Edge{wantEdge}) {
		t.Fatalf("parsed partial = goal:%+v tasks:%+v edges:%+v", goal, tasks, edges)
	}
	// Strict ParseGoalSpec must keep rejecting missing local Task IDs on complete cards.
	if _, _, _, err := ParseGoalSpec(partial); err == nil {
		t.Fatal("ParseGoalSpec unexpectedly accepted omitted local T-1")
	}
	badCases := []struct {
		name, body, rule string
	}{
		{"new-draft-task-id-dep", `{"title":"목표","spec":"s","tasks":[{"title":"작업","spec":"s","touches":["a.go"],"deps":["T-1"]}]}`, "deps_format"},
		{"ordinal-out-of-range", `{"id":"G-1","title":"목표","spec":"s","tasks":[{"title":"추가","spec":"s","touches":["b.go"],"deps":["2"]}]}`, "missing_dependency"},
		{"ordinal-hits-existing-id", `{"id":"G-1","title":"목표","spec":"s","tasks":[{"id":"T-1","title":"기존","spec":"s","touches":["a.go"]},{"title":"추가","spec":"s","touches":["b.go"],"deps":["1"]}]}`, "missing_dependency"},
		{"self-dep", `{"id":"G-1","title":"목표","spec":"s","tasks":[{"id":"T-1","title":"기존","spec":"s","touches":["a.go"],"deps":["T-1"]}]}`, "self_dependency"},
		{"duplicate-omitted-dep", `{"id":"G-1","title":"목표","spec":"s","tasks":[{"title":"추가","spec":"s","touches":["b.go"],"deps":["T-1","T-1"]}]}`, "duplicate_edge"},
		{"cycle-in-card", `{"id":"G-1","title":"목표","spec":"s","tasks":[{"title":"A","spec":"s","touches":["a.go"],"deps":["2"]},{"title":"B","spec":"s","touches":["b.go"],"deps":["1"]}]}`, "cycle"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, err := ParseDraftGoalSpec([]byte(tc.body))
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != tc.rule {
				t.Fatalf("got %v, want SpecError(%s)", err, tc.rule)
			}
		})
	}
}

func TestParseNewAndDraftGoalRequiresTasks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
	}{
		{"empty-tasks", `{"title":"새 목표","spec":"구현할 결과","tasks":[]}`},
		{"omitted-tasks", `{"title":"새 목표","spec":"구현할 결과"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, label := range []string{"new", "draft"} {
				var err error
				if label == "new" {
					_, _, _, err = ParseNewGoalSpec([]byte(tc.body))
				} else {
					_, _, _, err = ParseDraftGoalSpec([]byte(tc.body))
				}
				var se *SpecError
				if !errors.As(err, &se) || se.Rule != "tasks_required" || se.Path != "$.tasks" {
					t.Fatalf("%s(%s): got %v, want SpecError(tasks_required at $.tasks)", label, tc.name, err)
				}
			}
		})
	}
	// Existing-Goal update drafts and Goal-only patches remain valid without tasks.
	for _, body := range []string{
		`{"id":"G-1","title":"수정 목표","spec":"s","tasks":[]}`,
		`{"id":"G-1","title":"수정 목표","spec":"s"}`,
	} {
		if _, _, _, err := ParseDraftGoalSpec([]byte(body)); err != nil {
			t.Fatalf("ParseDraftGoalSpec existing goal %s: %v", body, err)
		}
	}
	if _, err := ParseGoalPatch([]byte(`{"id":"G-1","goal":{"title":"수정 목표"}}`)); err != nil {
		t.Fatalf("ParseGoalPatch goal-only: %v", err)
	}
}
