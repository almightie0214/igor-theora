package main

import (
	"context"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseConsoleMixedClosed(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"spec","tasks":[{"id":"active","title":"Active","spec":"spec","touches":["a.txt"]},{"id":"closed","title":"Closed","spec":"spec","touches":["c.txt"]}]}`)
	_, err := s.CloseGoal(t.Context(), "g", "retired", "human")
	designOK(t, err)
	designOK(t, s.Reopen(t.Context(), graph.TaskRef{GoalID: "g", ID: "active"}, "human"))
	d, err := consoleSnapshot(t.Context(), s, dir)
	designOK(t, err)
	if len(d.Tasks) != 3 || len(d.Inbox) != 0 {
		t.Fatal("individually closed Tasks became current work", d.Tasks, d.Inbox)
	}
}

func caseConsoleTaskDepsAndStage(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"Goal","spec":"spec","tasks":[{"id":"a","title":"A","spec":"spec","touches":["a.txt"]},{"id":"b","title":"B","spec":"spec","touches":["b.txt"]},{"id":"c","title":"C","spec":"spec","touches":["c.txt"],"deps":["a","b"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	a, b := graph.TaskRef{GoalID: "g", ID: "a"}, graph.TaskRef{GoalID: "g", ID: "b"}
	transitionTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	transitionTask(t, s, b, graph.Event{Kind: graph.AttemptStarted})
	for _, stage := range []string{"review", "maestro"} {
		if _, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "b", Attempt: 1, Round: 3, Stage: stage, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tasks) != 3 {
		t.Fatal(d.Tasks)
	}
	if d.Tasks[0]["stage"] != "review" || d.Tasks[0]["round"] != 3 || !reflect.DeepEqual(d.Tasks[1]["deps"], []string{"b"}) {
		t.Fatal(d.Tasks)
	}
	task, err := consoleTask(context.Background(), s, "g/c")
	if err != nil || !reflect.DeepEqual(task["before"], []string{"a", "b"}) {
		t.Fatalf("detail: %+v %v", task, err)
	}
	text := consoleGet(t, s, dir, "/api/task/g/b")
	if !strings.Contains(text, `"after":["c","goal-review"]`) || !strings.Contains(text, `"stage":"review"`) {
		t.Fatal(text)
	}
}
