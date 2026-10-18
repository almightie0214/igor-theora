package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

type goalAPIValue struct {
	ID, Title, Summary, Spec, Design, Status string
	Issue, Seq                               int
	Tasks                                    []goalAPITask
}

type goalAPITask struct {
	ID, Title, Status string
	Seq               int
}

func TestConsoleGoalAPI(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	goal := graph.Goal{ID: "g", Title: "Goal title", Summary: "Goal summary", Spec: "# Spec\n\n<raw>", Design: "# Design\n\n**canonical**"}
	// Registration order differs from the issue card's id order.
	tasks := []graph.Task{
		{GoalID: "g", ID: "z", Title: "Last", Spec: "z", Status: graph.Pending, Touches: []string{"core/"}},
		{GoalID: "g", ID: "a", Title: "First", Spec: "a", Status: graph.ReadyStatus, Touches: []string{"cmd/"}},
	}
	if err := s.AddGoal(ctx, goal, tasks, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGoalIssue(ctx, "g", 104); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Goal(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	var got goalAPIValue
	want := goalAPIValue{ID: goal.ID, Title: goal.Title, Summary: goal.Summary, Spec: goal.Spec, Design: goal.Design, Status: "open", Issue: 104, Seq: stored.Seq}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &got); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "goal-review", "z"} {
		storedTask, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		want.Tasks = append(want.Tasks, goalAPITask{ID: id, Title: storedTask.Title, Status: string(storedTask.Status), Seq: storedTask.Seq})
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("goal = %+v; want %+v", got, want)
	}
	if _, err := s.CloseGoal(ctx, "g", "closed for test", "human"); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "closed" || got.Tasks[0].Status != "blocked" || got.Tasks[1].Status != "blocked" {
		t.Fatalf("closed goal = %+v", got)
	}
}

func TestConsoleGoalAPIUnknown(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, path := range []string{"/api/goal/missing", "/api/goal/", "/api/goal/g/extra"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
		if out.Code != http.StatusNotFound {
			t.Fatalf("%s = %d %s", path, out.Code, out.Body)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err, code := consoleAPI(httptest.NewRequest("GET", "/api/goal/g", nil).WithContext(ctx), s, dir)
	if err == nil || code != http.StatusInternalServerError {
		t.Fatalf("failed store read = %d, %v", code, err)
	}
}
