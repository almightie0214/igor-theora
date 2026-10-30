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
	"time"
)

func TestGoalRegistration(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"GraphSurvivesReopen", checkGraphSurvivesReopen},
		{"RelatedGoals", checkRelatedRegistration},
		{"SwitchOnMerge", checkSwitchOnMergeRegistration},
		{"FreshReservedGoals", checkFreshReservedGoals},
		{"AddGoalIsAtomic", checkAddGoalIsAtomic},
		{"AddGoalRejectsUnregisteredDependency", checkAddGoalRejectsUnregisteredDependency},
		{"GoalSeqAssignedInOrder", checkGoalSeqAssignedInOrder},
		{"RevertsSurvivesReopen", checkRevertsSurvivesReopen},
		{"RevertsJSONBoundary", checkRevertsJSONBoundary},
		{"CheckFixRegistration", checkCheckFixRegistration},
		{"CheckFixRollback", checkCheckFixRollback},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSwitchOnMergeRegistration(t *testing.T) {
	for _, oldSchema := range []bool{false, true} {
		t.Run(fmt.Sprint(oldSchema), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "switch.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			addGoalText(t, s, seqGoal("old", "a"))
			if oldSchema {
				if _, err := s.db.Exec("ALTER TABLE tasks DROP COLUMN switch_on_merge"); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			assertTaskSwitch(t, s, graph.TaskRef{GoalID: "old", ID: "a"}, false)
			addGoalText(t, s, strings.Replace(seqGoal("new", "a"), `"spec":"s","touches"`, `"spec":"s","switch_on_merge":true,"touches"`, 1))
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ref := graph.TaskRef{GoalID: "new", ID: "a"}
			assertTaskSwitch(t, s, ref, true)
			for _, invalid := range []string{"NULL", "2"} {
				if _, err := s.db.Exec("UPDATE tasks SET switch_on_merge=" + invalid + " WHERE goal_id='new'"); err == nil {
					t.Fatalf("accepted switch_on_merge=%s", invalid)
				}
			}
			assertTaskSwitch(t, s, ref, true)
		})
	}
}

func assertTaskSwitch(t *testing.T, s *Store, ref graph.TaskRef, want bool) {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil || task.SwitchOnMerge != want {
		t.Fatalf("task switch: %+v %v; want %v", task, err, want)
	}
	bySeq, err := s.TaskBySeq(ctx, task.Seq)
	if err != nil || !reflect.DeepEqual(bySeq, task) {
		t.Fatalf("seq switch: %+v %v", bySeq, err)
	}
	_, tasks, _, err := s.GoalCard(ctx, ref.GoalID)
	found := false
	for _, value := range tasks {
		found = found || reflect.DeepEqual(value, task)
	}
	if err != nil || !found {
		t.Fatalf("card switch: %+v %v", tasks, err)
	}
	var stored bool
	if err := s.db.QueryRow("SELECT switch_on_merge FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID).Scan(&stored); err != nil || stored != want {
		t.Fatalf("stored switch: %v %v; want %v", stored, err, want)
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

func checkCheckFixRegistration(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "unrelated", "a")
	autoStartCommand(t, s, true, 0)
	run := newCheckFixRun(t, s)
	goal := graph.Goal{ID: "check-1", Title: "Fix", Spec: "Fix landing check"}
	tasks := []graph.Task{{GoalID: goal.ID, ID: "fix", Title: "Fix", Spec: "Fix", Status: graph.ReadyStatus, Touches: []string{"core/store/check.go"}, Allowed: []string{"core/store/"}}}
	if err := s.AddCheckFix(ctx, run, goal, tasks); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Task(ctx, graph.TaskRef{GoalID: goal.ID, ID: "fix"})
	if err != nil || stored.Seq == 0 || !reflect.DeepEqual(stored.Allowed, tasks[0].Allowed) || !reflect.DeepEqual(stored.Touches, tasks[0].Touches) {
		t.Fatal(stored, err)
	}
	state := executionState(t, s, goal.ID, "fix")
	if !state.Selected || state.Generation != 2 || state.FirstRequestOrder == 0 {
		t.Fatal(state)
	}
	checkExecutionSelected(t, s, "unrelated", "a", false, 0)
	linked, err := s.IsCheckFix(ctx, goal.ID)
	if err != nil || !linked {
		t.Fatal(linked, err)
	}
	checkCheckFixStopped(t, s, path, run, goal, tasks)
}

func checkCheckFixStopped(t *testing.T, s *Store, path string, run int64, goal graph.Goal, tasks []graph.Task) {
	ctx := context.Background()
	state := executionState(t, s, goal.ID, "fix")
	generation := executionCommand(t, s, 2, "goal", "stop", goal.ID)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.AddCheckFix(ctx, run, goal, tasks); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, other, goal.ID, "fix", false, generation)
	if got := executionState(t, other, goal.ID, "fix"); got.FirstRequestOrder != state.FirstRequestOrder {
		t.Fatal(got)
	}
	control, err := other.ExecutionControl(ctx)
	if err != nil || control.Generation != generation || !control.AutoStart {
		t.Fatal(control, err)
	}
	events, err := other.Events(ctx, run)
	if err != nil || len(events) != 1 || events[0].Payload != `{"fix_goal":"check-1"}` {
		t.Fatal(events, err)
	}
}

func checkCheckFixRollback(t *testing.T) {
	for _, row := range []struct{ name, setup string }{
		{"collision", "INSERT INTO goals(id,title,spec,seq,created_at) VALUES('check-1','Unrelated','Existing',6,'2026-01-01T00:00:00Z')"},
		{"selection", `CREATE TRIGGER reject_fix_selection BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'selection rejected'); END`},
		{"link", `CREATE TRIGGER reject_fix_link BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'link rejected'); END`},
		{"unfinished check", "UPDATE runs SET status='running',finished_at=NULL"},
		{"wrong stage", "UPDATE runs SET stage='retro'"},
		{"missing run", "DELETE FROM runs"},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, _ := newExecutionStore(t)
			ctx := context.Background()
			run := newCheckFixRun(t, s)
			if _, err := s.db.Exec(row.setup); err != nil {
				t.Fatal(err)
			}
			before := seqState(t, s)
			goal := graph.Goal{ID: "check-1", Title: "Fix"}
			tasks := []graph.Task{{GoalID: goal.ID, ID: "fix", Status: graph.ReadyStatus}}
			if err := s.AddCheckFix(ctx, run, goal, tasks); err == nil {
				t.Fatal("accepted failed registration")
			}
			if got := seqState(t, s); got != before {
				t.Fatalf("partial registration: %s; before %s", got, before)
			}
			control, err := s.ExecutionControl(ctx)
			if err != nil || control.Generation != 0 {
				t.Fatal(control, err)
			}
			events, err := s.Events(ctx, run)
			if err != nil || len(events) != 0 {
				t.Fatalf("partial link: %+v %v", events, err)
			}
		})
	}
}

func newCheckFixRun(t *testing.T, s *Store) int64 {
	ctx := context.Background()
	at := time.Now()
	run, err := s.StartCheckRun(ctx, Run{StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, run, "succeeded", "", `{"goal":"original","items":[{"item":"app","result":"fail","reason":"broken"}]}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	return run
}

func checkRevertsSurvivesReopen(t *testing.T) {
	for _, oldSchema := range []bool{false, true} {
		t.Run(fmt.Sprint(oldSchema), func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			ref := addTasks(t, s)
			if oldSchema {
				if _, err := s.db.Exec("ALTER TABLE tasks DROP COLUMN reverts"); err != nil {
					t.Fatal(err)
				}
			}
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
			goal, tasks, edges, err := graph.ParseGoalSpec([]byte(seqGoal("reverse", "t")))
			if err != nil {
				t.Fatal(err)
			}
			tasks[0].Reverts = "g/a"
			if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
				t.Fatal(err)
			}
			if _, err := s.UpdateGoal(ctx, []byte(`{"id":"reverse","update":[{"id":"t","title":"changed"}]}`), "human"); err != nil {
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
		})
	}
}

func checkRegisteredReverts(t *testing.T, s *Store) {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "reverse", ID: "t"})
	if err != nil || task.Reverts != "g/a" || task.Title != "changed" {
		t.Fatalf("revert task: %+v, %v", task, err)
	}
	stored, err := s.Tasks(ctx, "reverse")
	if err != nil || len(stored) != 1 || !reflect.DeepEqual(stored[0], task) {
		t.Fatalf("task list: %+v, %v", stored, err)
	}
}

func checkRevertsJSONBoundary(t *testing.T) {
	data := `{"id":"g","title":"G","spec":"S","tasks":[{"id":"t","title":"T","spec":"S","touches":["core/"]%s}]}`
	_, _, _, err := graph.ParseGoalSpec([]byte(fmt.Sprintf(data, `,"reverts":"other/t"`)))
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "unknown_key" || invalid.Path != "$.tasks[0].reverts" {
		t.Fatalf("Goal JSON reverts: %v", err)
	}
	s := newStore(t)
	addGoalText(t, s, fmt.Sprintf(data, ""))
	for _, key := range []string{"add", "update"} {
		patch := fmt.Sprintf(`{"id":"g",%q:[{"id":"t","reverts":"other/t"}]}`, key)
		_, err := s.UpdateGoal(context.Background(), []byte(patch), "human")
		if !errors.As(err, &invalid) || invalid.Rule != "unknown_key" || invalid.Path != "$."+key+"[0].reverts" {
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
	want := graph.Task{GoalID: "g", ID: "a", Title: "first", Spec: "a spec", Status: graph.ReadyStatus, Touches: []string{"core/graph/"}, ChecksRaw: "[]", Seq: 4}
	if err != nil || !reflect.DeepEqual(task, want) {
		t.Fatalf("task = %+v, %v", task, err)
	}
	tasks, err := s.Tasks(ctx, "g")
	if err != nil || len(tasks) != 3 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	edges, err := s.Edges(ctx, "g")
	if err != nil || !reflect.DeepEqual(edges, []graph.Edge{{GoalID: "g", FromGoal: "g", From: "a", To: "b"}, {GoalID: "g", FromGoal: "g", From: "a", To: "goal-review"}, {GoalID: "g", FromGoal: "g", From: "b", To: "goal-review"}}) {
		t.Fatalf("edges: %+v %v", edges, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || !reflect.DeepEqual(goals, []graph.Goal{{ID: "g", Title: "goal", Spec: "spec", Seq: 4, RelatedGoals: []string{}}}) {
		t.Fatalf("goals: %+v %v", goals, err)
	}
}

func checkAddGoalIsAtomic(t *testing.T) {
	for _, bad := range []graph.Task{
		{GoalID: "g", ID: "a", Status: graph.ReadyStatus},
		{GoalID: "absent", ID: "b", Status: graph.ReadyStatus},
	} {
		s := newStore(t)
		err := s.AddGoal(context.Background(), graph.Goal{ID: "g"}, []graph.Task{{GoalID: "g", ID: "a", Status: graph.ReadyStatus}, bad}, nil)
		if err == nil {
			t.Fatal("accepted invalid second task")
		}
		goals, err := s.Goals(context.Background())
		if err != nil || len(goals) != 0 {
			t.Fatalf("partial goal: %v, %v", goals, err)
		}
		tasks, err := s.Tasks(context.Background(), "g")
		if err != nil || len(tasks) != 0 {
			t.Fatalf("partial tasks: %v, %v", tasks, err)
		}
	}
	s := newStore(t)
	addTasks(t, s)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "replacement"}, nil, nil); err == nil {
		t.Fatal("duplicate goal accepted")
	}
	goals, err := s.Goals(context.Background())
	if err != nil || len(goals) != 1 || goals[0].Title != "goal" {
		t.Fatalf("duplicate changed goal: %v %v", goals, err)
	}
}

func checkAddGoalRejectsUnregisteredDependency(t *testing.T) {
	for _, dep := range []string{"absent/t1", "a/absent", "theora-briefer/brief", "theora-briefer/briefer", "theora-babysitter/babysitter"} {
		t.Run(dep, func(t *testing.T) {
			s := newStore(t)
			addGoalText(t, s, `{"id":"a","title":"A","spec":"A","tasks":[{"id":"t1","title":"T1","spec":"T1","touches":["core/store/"]}]}`)
			data := fmt.Sprintf(`{"id":"b","title":"B","spec":"B","tasks":[{"id":"t2","title":"T2","spec":"T2","touches":["core/store/"],"deps":[%q]}]}`, dep)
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
				if err := s.db.QueryRow("SELECT count(*) FROM " + table + " WHERE " + column + "='b'").Scan(&count); err != nil || count != 0 {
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
	want := "1:theora-designer,2:theora-retro,3:theora-lanes,4:g,5:h\n1:theora-designer/designer,2:theora-retro/retro,3:theora-lanes/lanes,4:g/c,5:g/a,6:g/b,7:g/goal-review,8:h/e,9:h/d,10:h/goal-review"
	if before != want {
		t.Fatalf("%s; want %s", before, want)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "c"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "h", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{"title":"new title","spec":"Goal spec"}}`), "human"); err != nil {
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
	goal, err := s.GoalBySeq(ctx, 6)
	task, taskErr := s.TaskBySeq(ctx, 11)
	if err != nil || taskErr != nil || goal.ID != "i" || task.GoalID != "i" {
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

func seqGoal(id string, ids ...string) string {
	parts := []string{}
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf(`{"id":%q,"title":%q,"spec":"s","touches":["core/store/"]}`, id, id))
	}
	return fmt.Sprintf(`{"id":%q,"title":"short","spec":"s","tasks":[%s]}`, id, strings.Join(parts, ","))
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
	goal, err := s.GoalBySeq(ctx, 1)
	task, taskErr := s.TaskBySeq(ctx, 1)
	if err != nil || taskErr != nil || goal.ID != DesignGoal || task.GoalID != DesignGoal || task.ID != DesignTask {
		t.Fatal(goal, task, err, taskErr)
	}
}
