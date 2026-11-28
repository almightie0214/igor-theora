package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGoalRegistration(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"GraphSurvivesReopen", checkGraphSurvivesReopen},
		{"RelatedGoals", checkRelatedRegistration},
		{"FreshReservedGoals", checkFreshReservedGoals},
		{"AddGoalIsAtomic", checkAddGoalIsAtomic},
		{"AddGoalRejectsUnregisteredDependency", checkAddGoalRejectsUnregisteredDependency},
		{"GoalSeqAssignedInOrder", checkGoalSeqAssignedInOrder},
		{"RevertsSurvivesReopen", checkRevertsSurvivesReopen},
		{"RevertsJSONBoundary", checkRevertsJSONBoundary},
		{"DesignRegisterOnce", checkDesignDraftRegisterOnce},
		{"DesignCrossChatUpdate", checkDesignDraftCrossChatUpdate},
		{"GoalRoomRegistration", checkDesignDraftGoalRoom},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkFreshReservedGoals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh.sqlite3")
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		goals, err := s.Goals(ctx)
		if err != nil || len(goals) != 0 {
			t.Fatal(goals, err)
		}
		usage, err := s.Usage(ctx, "")
		if err != nil || len(usage) != 0 {
			t.Fatal(usage, err)
		}
		if err := s.AddGoal(ctx, graph.Goal{ID: DesignGoal}, nil, nil); err == nil {
			t.Fatal("reserved Goal accepted")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func checkRevertsSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Reverts != "" {
		t.Fatalf("original task: %+v, %v", task, err)
	}
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(seqGoal("reverse", "t")))
	if err != nil {
		t.Fatal(err)
	}
	tasks[0].Reverts = "G-1/T-1"
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(ctx, []byte(`{"id":"G-2","update":[{"id":"T-4","title":"changed"}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkRegisteredReverts(t, s)
}

func checkRegisteredReverts(t *testing.T, s *Store) {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: "T-4"})
	if err != nil || task.Reverts != "G-1/T-1" || task.Title != "changed" {
		t.Fatalf("revert task: %+v, %v", task, err)
	}
	stored, err := s.Tasks(ctx, "G-2")
	if err != nil || len(stored) != 1 || !reflect.DeepEqual(stored[0], task) {
		t.Fatalf("task list: %+v, %v", stored, err)
	}
	revID, found, err := s.RevertGoal(ctx, "G-1")
	if err != nil || !found || revID != "G-2" {
		t.Fatalf("RevertGoal(G-1) = (%q, %v, %v); want (G-2, true, nil)", revID, found, err)
	}
}

func checkRevertsJSONBoundary(t *testing.T) {
	data := `{"title":"G","spec":"S","tasks":[{"title":"T","spec":"S","touches":["core/"]%s}]}`
	_, _, _, err := graph.ParseGoalSpec([]byte(fmt.Sprintf(data, `,"reverts":"G-2/T-1"`)))
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "unknown_key" || invalid.Path != "$.tasks[0].reverts" {
		t.Fatalf("Goal JSON reverts: %v", err)
	}
	s := newStore(t)
	addGoalText(t, s, fmt.Sprintf(data, ""))
	for _, tc := range []struct{ key, body string }{
		{"add", `{"reverts":"G-2/T-1"}`},
		{"update", `{"id":"T-1","reverts":"G-2/T-1"}`},
	} {
		patch := fmt.Sprintf(`{"id":"G-1",%q:[%s]}`, tc.key, tc.body)
		_, err := s.UpdateGoal(context.Background(), []byte(patch), "human")
		if !errors.As(err, &invalid) || invalid.Rule != "unknown_key" || invalid.Path != "$."+tc.key+"[0].reverts" {
			t.Fatalf("Goal patch reverts: %v", err)
		}
	}
}

func checkGraphSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	if _, err := s.db.Exec("UPDATE goals SET design='registered design' WHERE id='G-1'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	want := graph.Task{GoalID: "G-1", ID: "T-1", Title: "first", Spec: "a spec", Status: graph.ReadyStatus, Touches: []string{"core/graph/"}, ChecksRaw: "[]", Seq: 1}
	if err != nil || !reflect.DeepEqual(task, want) {
		t.Fatalf("task = %+v, %v", task, err)
	}
	tasks, err := s.Tasks(ctx, "G-1")
	if err != nil || len(tasks) != 3 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	edges, err := s.Edges(ctx, "G-1")
	if err != nil || !reflect.DeepEqual(edges, []graph.Edge{{GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "T-2"}, {GoalID: "G-1", FromGoal: "G-1", From: "T-1", To: "T-3"}, {GoalID: "G-1", FromGoal: "G-1", From: "T-2", To: "T-3"}}) {
		t.Fatalf("edges: %+v %v", edges, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || !reflect.DeepEqual(goals, []graph.Goal{{ID: "G-1", Title: "goal", Seq: 1, RelatedGoals: []string{}}}) {
		t.Fatalf("goals: %+v %v", goals, err)
	}
	checkRegisteredGoalDefinition(t, s)
}

func checkRegisteredGoalDefinition(t *testing.T, s *Store) {
	goal, err := s.Goal(t.Context(), "G-1")
	card, _, _, cardErr := s.GoalCard(t.Context(), "G-1")
	if err != nil || cardErr != nil || goal.Spec != "spec" || goal.Design != "registered design" || !reflect.DeepEqual(goal, card) {
		t.Fatalf("Goal definitions: %+v %+v %v %v", goal, card, err, cardErr)
	}
}

func checkAddGoalIsAtomic(t *testing.T) {
	for _, bad := range []graph.Task{
		{GoalID: "G-1", ID: "T-1", Status: graph.ReadyStatus},
		{GoalID: "G-99", ID: "T-2", Status: graph.ReadyStatus},
	} {
		s := newStore(t)
		err := s.AddGoal(context.Background(), graph.Goal{ID: "G-1"}, []graph.Task{{GoalID: "G-1", ID: "T-1", Status: graph.ReadyStatus}, bad}, nil)
		if err == nil {
			t.Fatal("accepted invalid second task")
		}
		goals, err := s.Goals(context.Background())
		if err != nil || len(goals) != 0 {
			t.Fatalf("partial goal: %v, %v", goals, err)
		}
		tasks, err := s.Tasks(context.Background(), "G-1")
		if err != nil || len(tasks) != 0 {
			t.Fatalf("partial tasks: %v, %v", tasks, err)
		}
	}
	s := newStore(t)
	addTasks(t, s)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "G-1", Title: "replacement"}, nil, nil); err == nil {
		t.Fatal("duplicate goal accepted")
	}
	goals, err := s.Goals(context.Background())
	if err != nil || len(goals) != 1 || goals[0].Title != "goal" {
		t.Fatalf("duplicate changed goal: %v %v", goals, err)
	}
}

func checkAddGoalRejectsUnregisteredDependency(t *testing.T) {
	for _, dep := range []string{"G-9/T-1", "G-1/T-9"} {
		t.Run(dep, func(t *testing.T) {
			s := newStore(t)
			addGoalText(t, s, `{"title":"A","spec":"A","tasks":[{"title":"T1","spec":"T1","touches":["core/store/"]}]}`)
			data := fmt.Sprintf(`{"title":"B","spec":"B","tasks":[{"title":"T2","spec":"T2","touches":["core/store/"],"deps":[%q]}]}`, dep)
			goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
			if err != nil {
				t.Fatal(err)
			}
			err = s.AddGoal(context.Background(), goal, tasks, edges)
			var se *graph.SpecError
			if !errors.As(err, &se) || se.Rule != "missing_dependency" || se.Path != "$.tasks[0].deps[0]" || se.Detail != dep+" is not registered" {
				t.Fatalf("error: %v", err)
			}
			for _, table := range []string{"goals", "tasks", "task_edges"} {
				column := "goal_id"
				if table == "goals" {
					column = "id"
				}
				var count int
				if err := s.db.QueryRow("SELECT count(*) FROM " + table + " WHERE " + column + "='G-2'").Scan(&count); err != nil || count != 0 {
					t.Fatalf("partial %s: %d %v", table, count, err)
				}
			}
		})
	}
}

func checkGoalSeqAssignedInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	assertReservedSeq(t, s)
	addSeqGoal(t, s, seqGoal("g", "c", "a", "b"))
	addSeqGoal(t, s, seqGoal("h", "e", "d"))
	before := seqState(t, s)
	want := "-5:-5,-4:-4,-3:-3,-2:-2,-1:-1,1:G-1,2:G-2\n-5:-5/-5,-4:-4/-4,-3:-3/-3,-2:-2/-2,-1:-1/-1,1:G-1/T-1,2:G-1/T-2,3:G-1/T-3,4:G-1/T-4,5:G-2/T-5,6:G-2/T-6,7:G-2/T-7"
	if before != want {
		t.Fatalf("%s; want %s", before, want)
	}
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted})
	moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "test"})
	if err := s.Reopen(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "G-2", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(ctx, []byte(`{"id":"G-1","goal":{"title":"new title","spec":"Goal spec"}}`), "human"); err != nil {
		t.Fatal(err)
	}
	if after := seqState(t, s); after != before {
		t.Fatal(after)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := seqState(t, s); after != before {
		t.Fatal(after)
	}
	addSeqGoal(t, s, seqGoal("i", "t"))
	goal, err := s.GoalBySeq(ctx, 3)
	task, taskErr := s.TaskBySeq(ctx, 8)
	if err != nil || taskErr != nil || goal.ID != "G-3" || task.GoalID != "G-3" || task.ID != "T-8" {
		t.Fatal(goal, task, err, taskErr)
	}
}

func addGoalText(t *testing.T, s *Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func reviewGoalJSON(t *testing.T, s *Store, id, design string) []byte {
	tasks, err := s.Tasks(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defs := []map[string]any{}
	for _, task := range tasks {
		deps := []string{}
		for _, edge := range edges {
			if edge.To == task.ID {
				deps = append(deps, edge.From)
			}
		}
		allowed := task.Allowed
		if allowed == nil {
			allowed = []string{}
		}
		defs = append(defs, map[string]any{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": task.Touches, "allowed": allowed, "deps": deps})
	}
	data, err := json.Marshal(map[string]any{"id": id, "title": "Goal", "spec": "Goal spec", "design": design, "tasks": defs})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func seqGoal(title string, ids ...string) string {
	parts := []string{}
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf(`{"title":%q,"spec":"s","touches":["core/store/"]}`, id))
	}
	return fmt.Sprintf(`{"title":%q,"spec":"s","tasks":[%s]}`, title, strings.Join(parts, ","))
}

func addSeqGoal(t *testing.T, s *Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func seqState(t *testing.T, s *Store) string {
	return seqRows(t, s, "SELECT printf('%d:%s',seq,id) FROM goals ORDER BY seq") + "\n" + seqRows(t, s, "SELECT printf('%d:%s/%s',seq,goal_id,id) FROM tasks ORDER BY seq")
}

func seqRows(t *testing.T, s *Store, query string) string {
	rows, err := s.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	parts := []string{}
	for rows.Next() {
		var part string
		if err := rows.Scan(&part); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, part)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(parts, ",")
}

func assertReservedSeq(t *testing.T, s *Store) {
	ctx := context.Background()
	for i, id := range []string{DesignGoal, RetroGoal, LanesGoal, CheckGoal, WikiGoal} {
		seq := -(i + 1)
		goal, err := s.GoalBySeq(ctx, seq)
		task, taskErr := s.TaskBySeq(ctx, seq)
		if err != nil || taskErr != nil || goal.ID != id || task.GoalID != id || task.ID != id {
			t.Fatal(seq, goal, task, err, taskErr)
		}
	}
}
