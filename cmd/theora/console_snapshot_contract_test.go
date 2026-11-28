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
	addSeqGoal(t, s, `{"title":"Goal","spec":"spec","tasks":[{"title":"Active","spec":"spec","touches":["a.txt"]},{"title":"Closed","spec":"spec","touches":["c.txt"]}]}`)
	_, err := s.CloseGoal(t.Context(), "G-1", "retired", "human")
	designOK(t, err)
	designOK(t, s.Reopen(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "human"))
	d, err := consoleSnapshot(t.Context(), s, dir)
	designOK(t, err)
	if len(d.Tasks) != 3 || len(d.Inbox) != 0 {
		t.Fatal("individually closed Tasks became current work", d.Tasks, d.Inbox)
	}
}

func caseConsoleTaskDepsAndStage(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(`{"title":"Goal","spec":"spec","tasks":[{"title":"A","spec":"spec","touches":["a.txt"]},{"title":"B","spec":"spec","touches":["b.txt"]},{"title":"C","spec":"spec","touches":["c.txt"],"deps":["1","2"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	a, b := graph.TaskRef{GoalID: "G-1", ID: "T-1"}, graph.TaskRef{GoalID: "G-1", ID: "T-2"}
	transitionTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	transitionTask(t, s, b, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.StartRun(context.Background(), store.Run{GoalID: "G-1", TaskID: "T-2", Attempt: 1, Round: 3, Stage: "review", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tasks) != 3 {
		t.Fatal(d.Tasks)
	}
	if d.Tasks[0]["stage"] != "review" || d.Tasks[0]["round"] != 3 || !reflect.DeepEqual(d.Tasks[1]["deps"], []string{"T-2"}) {
		t.Fatal(d.Tasks)
	}
	task, err := consoleTask(context.Background(), s, "G-1/T-3")
	if err != nil || !reflect.DeepEqual(task["before"], []string{"T-1", "T-2"}) {
		t.Fatalf("detail: %+v %v", task, err)
	}
	text := consoleGet(t, s, dir, "/api/task/G-1/T-2")
	if !strings.Contains(text, `"after":["T-3","T-4"]`) || !strings.Contains(text, `"stage":"review"`) {
		t.Fatal(text)
	}
}
