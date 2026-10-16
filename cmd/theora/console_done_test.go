package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDoneViews(t *testing.T) {
	t.Run("API", TestConsoleProjectDonePage)
	runDoneScript(t, "done-views")
	runTableConsole(t, "done")
}

func TestConsoleDoneTime(t *testing.T) { runDoneScript(t, "done-time") }

func runDoneScript(t *testing.T, mode string) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "console_project_route_test.mjs", mode)
	cmd.Dir = consoleModuleDir(t, "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

type projectDoneResult struct {
	View         string
	Rows, Groups []consoleRow
	Total, Page  int
}

func TestConsoleProjectDonePage(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedDoneMatrix(t, a, sa)
	seedDoneMatrix(t, b, sb)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	read := func(q string) projectDoneResult {
		var result projectDoneResult
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done"+q), &result)
		return result
	}
	first := read("")
	if !reflect.DeepEqual(first, read("?view=goals&sort=completed&dir=desc")) || first.Total != 6 || first.View != "goals" || len(first.Rows) != 0 {
		t.Fatal(first)
	}
	checkDoneMatrix(t, read)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a}, {Path: b}})
	if !reflect.DeepEqual(first.Groups, read("").Groups) {
		t.Fatal("registry order changed ties")
	}
	checkDoneFilters(t, read)
	checkDonePages(t, sa, sb, read)
	for _, q := range []string{"sort=done", "view=done", "sort=goal%7Ctask", "view=goals%7Ctasks", "sort=goal&dir=up", "dir=asc&dir=desc", "view=tasks&view=goals", "sort=task&sort=goal", "view=", "sort=", "dir="} {
		r := httptest.NewRequest("GET", "http://localhost:1234/api/project-done?"+q, nil)
		out := httptest.NewRecorder()
		uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, r)
		if out.Code != 400 {
			t.Fatalf("%s: %d %s", q, out.Code, out.Body)
		}
	}
	checkProjectDoneInstants(t)
}

// Each project has identical values, deliberately non-lexical IDs, and insertion
// order opposite task-number order. Read the real stores through the HTTP API.
func seedDoneMatrix(t *testing.T, dir string, s *store.Store) {
	for i, id := range []string{"zulu", "alpha", "middle"} {
		tasks := []graph.Task{{GoalID: id, ID: "z", Title: "Zulu", Spec: "matrix keep", Status: graph.ReadyStatus}, {GoalID: id, ID: "a", Title: "alpha", Spec: "matrix", Status: graph.ReadyStatus}}
		if err := s.AddGoal(context.Background(), graph.Goal{ID: id, Title: []string{"Zulu", "alpha", "Middle"}[i]}, tasks, nil); err != nil {
			t.Fatal(err)
		}
		for j, task := range tasks {
			finishProjectTask(t, s, id, task.ID, time.Date(2026, 1, 1, 0, i*10+j, 0, 0, time.UTC))
		}
	}
	if _, err := s.CloseGoal(context.Background(), "alpha", "fixture", "human"); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	queries := []string{
		"UPDATE goals SET seq=seq+1000",
		"UPDATE goals SET seq=CASE id WHEN 'zulu' THEN 2 WHEN 'alpha' THEN 9 WHEN 'middle' THEN 10 ELSE seq END",
		"UPDATE tasks SET seq=seq+1000",
		"UPDATE tasks SET seq=CASE id WHEN 'a' THEN 2 WHEN 'z' THEN 10 ELSE seq END WHERE goal_id='zulu'",
		"UPDATE tasks SET attempt=CASE id WHEN 'z' THEN 3 ELSE 1 END WHERE goal_id='zulu'",
		"UPDATE tasks SET attempt=2 WHERE goal_id='alpha'",
	}
	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func checkDoneMatrix(t *testing.T, read func(string) projectDoneResult) {
	// Expected primary order, independently listed, with numeric Goal and Task
	// order unlike IDs. Equal aggregate attempt values exercise the stable keys.
	groupOrders := map[string][]string{
		"goal/asc": {"zulu", "alpha", "middle"}, "goal/desc": {"middle", "alpha", "zulu"},
		"task/asc": {"alpha", "middle", "zulu"}, "task/desc": {"zulu", "middle", "alpha"},
		"attempt/asc": {"middle", "zulu", "alpha"}, "attempt/desc": {"zulu", "alpha", "middle"},
		"completed/asc": {"zulu", "alpha", "middle"}, "completed/desc": {"middle", "alpha", "zulu"},
	}
	taskOrders := map[string][]string{
		"goal/asc":       {"zulu/a", "zulu/z", "alpha/z", "alpha/a", "middle/z", "middle/a"},
		"goal/desc":      {"middle/a", "middle/z", "alpha/a", "alpha/z", "zulu/z", "zulu/a"},
		"task/asc":       {"zulu/a", "alpha/a", "middle/a", "zulu/z", "alpha/z", "middle/z"},
		"task/desc":      {"zulu/z", "alpha/z", "middle/z", "zulu/a", "alpha/a", "middle/a"},
		"attempt/asc":    {"zulu/a", "middle/z", "middle/a", "alpha/z", "alpha/a", "zulu/z"},
		"attempt/desc":   {"zulu/z", "alpha/z", "alpha/a", "zulu/a", "middle/z", "middle/a"},
		"completed/asc":  {"zulu/z", "zulu/a", "alpha/z", "alpha/a", "middle/z", "middle/a"},
		"completed/desc": {"middle/a", "middle/z", "alpha/a", "alpha/z", "zulu/a", "zulu/z"},
	}
	base := read("?view=tasks")
	if !reflect.DeepEqual(base, read("?view=tasks&sort=completed&dir=desc")) {
		t.Fatal("Task default order")
	}
	ids := []string{}
	for _, r := range base.Rows {
		if !containsDoneID(ids, r["project"].(string)) {
			ids = append(ids, r["project"].(string))
		}
	}
	sort.Strings(ids)
	for key, want := range groupOrders {
		parts := strings.Split(key, "/")
		d := read("?view=goals&sort=" + parts[0] + "&dir=" + parts[1])
		got := []string{}
		for _, g := range d.Groups {
			got = append(got, g["project"].(string)+"/"+g["goal"].(string))
			checkDoneAggregate(t, g)
			checkDoneChildren(t, g, key)
		}
		expanded := doneGroupKeys(parts, want, ids)
		if !reflect.DeepEqual(got, expanded) {
			t.Fatalf("groups %s: %v want %v", key, got, expanded)
		}
		checkDoneTaskOrder(t, read, parts, taskOrders[key], ids)
		if parts[1] == map[string]string{"goal": "asc", "task": "asc", "attempt": "desc", "completed": "desc"}[parts[0]] {
			for _, v := range []string{"goals", "tasks"} {
				if !reflect.DeepEqual(read("?view="+v+"&sort="+parts[0]), read("?view="+v+"&sort="+parts[0]+"&dir="+parts[1])) {
					t.Fatal("implicit direction", key)
				}
			}
		}
	}
}

func doneGroupKeys(parts, want, ids []string) []string {
	expanded := []string{}
	chunks := []int{1, 1, 1}
	if parts[0] == "attempt" {
		chunks = []int{1, 2}
		if parts[1] == "desc" {
			chunks = []int{2, 1}
		}
	}
	start := 0
	for _, count := range chunks {
		for _, id := range ids {
			for _, g := range want[start : start+count] {
				expanded = append(expanded, id+"/"+g)
			}
		}
		start += count
	}

	return expanded
}

func checkDoneChildren(t *testing.T, g consoleRow, key string) {
	child := []string{}
	for _, raw := range g["rows"].([]any) {
		child = append(child, raw.(map[string]any)["id"].(string))
	}
	orders := map[string][]string{
		"goal/asc": {"z", "a"}, "goal/desc": {"a", "z"},
		"task/asc": {"a", "z"}, "task/desc": {"z", "a"},
		"attempt/asc": {"z", "a"}, "attempt/desc": {"z", "a"},
		"completed/asc": {"z", "a"}, "completed/desc": {"a", "z"},
	}
	if g["goal"] == "zulu" {
		orders["goal/asc"], orders["goal/desc"] = []string{"a", "z"}, []string{"z", "a"}
		orders["attempt/asc"] = []string{"a", "z"}
	}
	expected := orders[key]
	if !reflect.DeepEqual(child, expected) {
		t.Fatalf("children %s %s: %v want %v", key, g["goal"], child, expected)
	}
}

func containsDoneID(ids []string, id string) bool {
	for _, s := range ids {
		if s == id {
			return true
		}
	}
	return false
}

func checkDoneTaskOrder(t *testing.T, read func(string) projectDoneResult, parts, want, ids []string) {
	d := read("?view=tasks&sort=" + parts[0] + "&dir=" + parts[1])
	got := []string{}
	for _, r := range d.Rows {
		got = append(got, r["project"].(string)+"/"+r["goal"].(string)+"/"+r["id"].(string))
	}
	expected := []string{}
	// For Goal sorting the project ID is part of the directional primary key;
	// for other columns project ID is an ascending, direction-independent tie.
	if parts[0] == "goal" {
		projects := append([]string{}, ids...)
		if parts[1] == "desc" {
			projects[0], projects[1] = projects[1], projects[0]
		}
		for n := 0; n < len(want); n += 2 {
			for _, id := range projects {
				expected = append(expected, id+"/"+want[n], id+"/"+want[n+1])
			}
		}
	} else {
		chunks := map[string][]int{"task": {3, 3}, "completed": {1, 1, 1, 1, 1, 1}, "attempt": {3, 2, 1}}[parts[0]]
		if parts[0] == "attempt" && parts[1] == "desc" {
			chunks = []int{1, 2, 3}
		}
		start := 0
		for _, count := range chunks {
			for _, id := range ids {
				for _, key := range want[start : start+count] {
					expected = append(expected, id+"/"+key)
				}
			}
			start += count
		}
	}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("tasks %v: %v want %v", parts, got, expected)
	}
	if d.View != "tasks" || len(d.Groups) != 0 || d.Total != 12 {
		t.Fatal(d)
	}
}

func checkDoneAggregate(t *testing.T, g consoleRow) {
	rows := g["rows"].([]any)
	sum, latest := float64(0), time.Time{}
	for _, r := range rows {
		row := r.(map[string]any)
		sum += row["attempt"].(float64)
		at, _ := time.Parse(time.RFC3339Nano, row["updated_at"].(string))
		if at.After(latest) {
			latest = at
		}
	}
	at, _ := time.Parse(time.RFC3339Nano, g["completed_at"].(string))
	if g["count"] != float64(len(rows)) || g["attempts"] != sum || !at.Equal(latest) || g["closed"] != (g["goal"] == "alpha") {
		t.Fatal(g)
	}
}

func checkDoneFilters(t *testing.T, read func(string) projectDoneResult) {
	d := read("?q=keep")
	if d.Total != 6 {
		t.Fatal(d)
	}
	for _, g := range d.Groups {
		if g["count"] != float64(1) || len(g["rows"].([]any)) != 1 {
			t.Fatal(g)
		}
	}
	id := d.Groups[0]["project"].(string)
	for _, view := range []string{"goals", "tasks"} {
		d = read("?q=keep&project=" + id + "&view=" + view)
		if d.Total != 3 {
			t.Fatal(d)
		}
		for _, r := range append(d.Rows, d.Groups...) {
			if r["project"] != id {
				t.Fatal(r)
			}
		}
	}
}

func checkDonePages(t *testing.T, a, b *store.Store, read func(string) projectDoneResult) {
	seedDonePages(t, a, b)
	for _, view := range []string{"goals", "tasks"} {
		first, second := read("?view="+view), read("?view="+view+"&page=2")
		total := 58
		if view == "tasks" {
			total = 172
		}
		if first.Total != total || second.Total != total || second.Page != 2 {
			t.Fatal(first.Total, second.Total)
		}
		if view == "goals" {
			checkDoneGoalPage(t, first, second)
		} else if len(first.Rows) != 50 || len(second.Rows) != 50 || len(first.Groups) != 0 {
			t.Fatal(first, second)
		}
		beyond := read("?view=" + view + "&page=9223372036854775807")
		if len(beyond.Rows)+len(beyond.Groups) != 0 || beyond.Total != total {
			t.Fatal(beyond)
		}
	}
}

func checkDoneGoalPage(t *testing.T, first, second projectDoneResult) {
	if len(first.Groups) != 50 || len(second.Groups) != 8 || len(first.Rows) != 0 {
		t.Fatal(first, second)
	}
	for _, g := range append(first.Groups, second.Groups...) {
		if g["goal"] == "page-00" && len(g["rows"].([]any)) != 55 {
			t.Fatal("split Goal", g)
		}
	}
}

func seedDonePages(t *testing.T, a, b *store.Store) {
	for _, s := range []*store.Store{a, b} {
		for i := 0; i < 26; i++ {
			id := fmt.Sprintf("page-%02d", i)
			tasks := []graph.Task{{GoalID: id, ID: "t", Title: "page", Status: graph.ReadyStatus}}
			if i == 0 {
				for n := 1; n < 55; n++ {
					tasks = append(tasks, graph.Task{GoalID: id, ID: fmt.Sprint(n), Title: "page", Status: graph.ReadyStatus})
				}
			}
			if err := s.AddGoal(context.Background(), graph.Goal{ID: id, Title: id}, tasks, nil); err != nil {
				t.Fatal(err)
			}
			for _, task := range tasks {
				finishProjectTask(t, s, id, task.ID, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
			}
		}
	}
}

func checkProjectDoneInstants(t *testing.T) {
	a := consoleRow{"project": "p", "goal_seq": 2, "seq": 1, "updated_at": "2026-01-01T10:00:00+09:00"}
	b := consoleRow{"project": "p", "goal_seq": 2, "seq": 2, "updated_at": "2026-01-01T02:00:00Z"}
	if !consoleProjectDoneLess(b, a, "completed", "desc", false, true) {
		t.Fatal("compared timestamp spelling")
	}
	b["updated_at"] = "2026-01-01T01:00:00Z"
	for _, dir := range []string{"asc", "desc"} {
		if !consoleProjectDoneLess(a, b, "completed", dir, false, true) || consoleProjectDoneLess(b, a, "completed", dir, false, true) {
			t.Fatal("unstable instant ties")
		}
	}
}
