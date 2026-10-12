package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreGoalDesignRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s := openGoalDB(t, path)
	ctx := context.Background()
	design := "# Design\n\n본문 `code`\n"
	addDesignGoal(t, s, "g", design, true)
	addDesignGoal(t, s, "plain", "", false)
	assertDesign(t, s, "g", design)
	assertDesign(t, s, "plain", "")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openGoalDB(t, path)
	defer s.Close()
	assertDesign(t, s, "g", design)
	goals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, goal := range goals {
		if goal.ID == "g" {
			found = goal.Design == design && goal.Issue == 0 && goal.PR == 0 && goal.LandedCommit == ""
		}
	}
	if !found {
		t.Fatalf("goals list lost design: %+v", goals)
	}
}

func TestStoreAddTaskRequiresTouches(t *testing.T) {
	s := newStore(t)
	addDesignGoal(t, s, "g", "design", true)
	before := goalUpdateSnapshot(t, s)
	for _, touches := range [][]string{nil, {}} {
		err := s.AddTask(context.Background(), "g", graph.Task{ID: "fix", Title: "fix", Spec: "fix", Touches: touches})
		var se *graph.SpecError
		if !errors.As(err, &se) || se.Rule != "touches_required" || se.Path != "$.touches" {
			t.Fatal(err)
		}
		if before != goalUpdateSnapshot(t, s) {
			t.Fatal("rejected task changed storage")
		}
	}
}

func TestStoreAddTaskRejectsLandedGoal(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addDesignGoal(t, s, "g", "design", true)
	before := mustGoalTasks(t, s, "g")
	if len(before) != 1 {
		t.Fatal(before)
	}
	added := graph.Task{ID: "fix-1", Title: "fix", Spec: "fix spec", Status: graph.Running, Attempt: 4, Touches: []string{"core/store/"}}
	if err := s.AddTask(ctx, "g", added); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "fix-1"})
	if err != nil {
		t.Fatal(err)
	}
	assertReadyTask(t, task, before[0].Seq)
	if err := s.AddTask(ctx, "g", added); err == nil {
		t.Fatal("duplicate task accepted")
	}
	if err := s.AddTask(ctx, "missing", added); !errors.Is(err, ErrGoalNotFound) {
		t.Fatalf("missing goal: %v", err)
	}
	if _, err := s.db.Exec("UPDATE goals SET landed_commit=? WHERE id=?", "abc123def456", "g"); err != nil {
		t.Fatal(err)
	}
	snapshot := goalUpdateSnapshot(t, s)
	err = s.AddTask(ctx, "g", graph.Task{ID: "fix-2", Title: "later", Spec: "later", Touches: []string{"core/store/"}})
	assertLandedRejected(t, err)
	tasks := mustGoalTasks(t, s, "g")
	if len(tasks) != 2 || snapshot != goalUpdateSnapshot(t, s) {
		t.Fatalf("landed add changed store: %+v", tasks)
	}
}

func TestGoalUpdateChangesDesign(t *testing.T) {
	s := newStore(t)
	addDesignGoal(t, s, "g", "v1", true)
	assertDesignUpdate(t, s, designGoalJSON(t, "g", "v2", true), "human", "v2", 1)
	assertDesignUpdate(t, s, designGoalJSON(t, "g", "v1", true), "maestro", "v1", 1)
	assertDesignUpdate(t, s, designGoalJSON(t, "g", "v1", false), "human", "v1", 0)
	assertDesignUpdate(t, s, designGoalJSON(t, "g", "", true), "human", "", 1)
	if _, err := s.db.Exec("UPDATE goals SET design=?,landed_commit=? WHERE id=?", "kept", "abc123def456", "g"); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	rejectLandedUpdate(t, s, designGoalJSON(t, "g", "next", true), before)
	title := strings.Replace(string(designGoalJSON(t, "g", "kept", true)), `"title":"goal"`, `"title":"other"`, 1)
	rejectLandedUpdate(t, s, []byte(title), before)
}

func TestGoalColumnsAddedOnOldDB(t *testing.T) {
	path := oldGoalCardDB(t)
	s := openGoalDB(t, path)
	assertMigratedGoal(t, s, "", 0, 0, "")
	assertGoalCardColumns(t, s)
	if _, err := s.db.Exec(`UPDATE goals SET design=?,issue=?,pr=?,landed_commit=? WHERE id='kept'`, "body", 4, 8, "deadbeef"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openGoalDB(t, path)
	defer s.Close()
	assertMigratedGoal(t, s, "body", 4, 8, "deadbeef")
	assertGoalCardColumns(t, s)
}

func mustGoalTasks(t *testing.T, s *Store, id string) []graph.Task {
	tasks, err := s.Tasks(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return tasks
}

func assertReadyTask(t *testing.T, task graph.Task, beforeSeq int) {
	if task.Status != graph.ReadyStatus || task.Attempt != 0 || task.BlockedReason != "" || task.MergedCommit != "" {
		t.Fatalf("lifecycle: %+v", task)
	}
	if task.Seq <= beforeSeq || task.Title != "fix" || task.Spec != "fix spec" || !reflect.DeepEqual(task.Touches, []string{"core/store/"}) {
		t.Fatalf("identity: %+v", task)
	}
}

func assertLandedRejected(t *testing.T, err error) {
	var se *graph.SpecError
	if !errors.As(err, &se) || se.Rule != "goal_landed" {
		t.Fatalf("landed: %v", err)
	}
}

func assertDesignUpdate(t *testing.T, s *Store, data []byte, by, design string, count int) {
	got, err := s.UpdateGoal(context.Background(), data, by)
	goal, readErr := s.Goal(context.Background(), "g")
	if err != nil || readErr != nil || got != count || goal.Design != design {
		t.Fatalf("%s design: %+v count=%d err=%v %v", by, goal, got, err, readErr)
	}
	if goal.Issue != 0 || goal.PR != 0 || goal.LandedCommit != "" || goal.Title != "goal" {
		t.Fatalf("card fields: %+v", goal)
	}
}

func rejectLandedUpdate(t *testing.T, s *Store, data []byte, before string) {
	count, err := s.UpdateGoal(context.Background(), data, "human")
	assertLandedRejected(t, err)
	if count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("landed update applied: count=%d err=%v", count, err)
	}
}

func oldGoalCardDB(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := stripGoalCardColumns(schema)
	if old == "" {
		t.Fatal("old schema still has goal card columns")
	}
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO goals(id,title,spec,summary,seq,created_at) VALUES('kept','K','spec','sum',9,'2020-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	assertNoGoalCardColumns(t, db)
	return path
}

func stripGoalCardColumns(text string) string {
	old := strings.NewReplacer(
		"  design TEXT NOT NULL DEFAULT '',\n", "",
		"  design_published TEXT NOT NULL DEFAULT '',\n", "",
		"  issue INTEGER NOT NULL DEFAULT 0,\n", "",
		"  pr INTEGER NOT NULL DEFAULT 0,\n", "",
		"  landed_commit TEXT NOT NULL DEFAULT '',\n", "",
	).Replace(text)
	if old == text || strings.Contains(old, "landed_commit") || strings.Contains(old, "design TEXT") {
		return ""
	}
	return old
}

func assertNoGoalCardColumns(t *testing.T, db *sql.DB) {
	names := goalColumnNames(t, db)
	for _, name := range []string{"design", "issue", "pr", "landed_commit"} {
		if strings.Contains(names, name) {
			t.Fatal(names)
		}
	}
}

func assertMigratedGoal(t *testing.T, s *Store, design string, issue, pr int, landed string) {
	goal, err := s.Goal(context.Background(), "kept")
	if err != nil {
		t.Fatal(err)
	}
	if goal.Title != "K" || goal.Summary != "sum" || goal.Seq != 9 {
		t.Fatalf("identity: %+v", goal)
	}
	if goal.Design != design || goal.Issue != issue || goal.PR != pr || goal.LandedCommit != landed {
		t.Fatalf("card: %+v", goal)
	}
}

func openGoalDB(t *testing.T, path string) *Store {
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func addDesignGoal(t *testing.T, s *Store, id, design string, set bool) {
	goal, tasks, edges, err := graph.ParseGoalSpec(designGoalJSON(t, id, design, set))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func designGoalJSON(t *testing.T, id, design string, set bool) []byte {
	body := map[string]any{
		"id": id, "title": "goal", "spec": "spec",
		"tasks": []any{map[string]any{"id": "t", "title": "task", "spec": "spec", "touches": []string{"core/store/"}}},
	}
	if set {
		body["design"] = design
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertDesign(t *testing.T, s *Store, id, design string) {
	goal, err := s.Goal(context.Background(), id)
	if err != nil || goal.Design != design || goal.Issue != 0 || goal.PR != 0 || goal.LandedCommit != "" {
		t.Fatalf("%s: %+v %v", id, goal, err)
	}
}

func assertGoalCardColumns(t *testing.T, s *Store) {
	rows, err := s.db.Query("PRAGMA table_info(goals)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]struct {
		typ     string
		notNull int
		def     string
	}{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &def, &pk); err != nil {
			t.Fatal(err)
		}
		found[name] = struct {
			typ     string
			notNull int
			def     string
		}{typ, notNull, def.String}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		typ     string
		notNull int
		def     string
	}{
		"design":        {"TEXT", 1, "''"},
		"issue":         {"INTEGER", 1, "0"},
		"pr":            {"INTEGER", 1, "0"},
		"landed_commit": {"TEXT", 1, "''"},
	}
	for name, column := range want {
		got, ok := found[name]
		if !ok || got != column {
			t.Fatalf("%s: got %+v want %+v", name, got, column)
		}
	}
}

func goalColumnNames(t *testing.T, db *sql.DB) string {
	rows, err := db.Query("PRAGMA table_info(goals)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &def, &pk); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(names, ",")
}
