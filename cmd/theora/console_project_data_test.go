package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleProjectData(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	for i, s := range []*store.Store{sa, sb} {
		seedProjectBoard(t, s, i+1)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: a}})
	// These deliberately invalid operational files must not affect read views.
	writeTestFile(t, filepath.Join(b, ".theora", "data", "run.state"), "invalid")
	writeTestFile(t, filepath.Join(b, ".theora", "config", "theora.json"), "invalid")
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.state"), `{"auth_paused":{"provider":"codex"}}`)
	before := consoleGet(t, sa, a, "/api/snapshot")
	var d struct {
		consoleProjectData
		Engine, Control, Inbox, Judge json.RawMessage
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	if d.Partial || !reflect.DeepEqual([]int{len(d.Projects), len(d.Tasks), len(d.Goals), len(d.GraphSources), len(d.GoalTasks)}, []int{2, 4, 6, 2, 14}) {
		t.Fatalf("combined view: %+v", d)
	}
	if d.Engine != nil || d.Control != nil || d.Inbox != nil || d.Judge != nil {
		t.Fatal("operational state leaked into read view")
	}
	if !reflect.DeepEqual(d.Counts, map[string]int{"ready": 1, "pending": 3, "blocked": 0, "running": 0, "done": 4}) {
		t.Fatal(d.Counts)
	}
	checkProjectBoardSources(t, d.consoleProjectData)
	checkProjectBoardFilter(t, sa, a, d.Projects[1].ID)
	checkProjectClosedDone(t, sa, a)
	if after := consoleGet(t, sa, a, "/api/snapshot"); after != before {
		t.Fatal("multi-project reads changed the original snapshot")
	}
	checkProjectBoardUnpaged(t, sa, a)
	checkProjectDataFailures(t, home, a, b, sa)
}

func TestConsoleProjectGraphSearch(t *testing.T) {
	projectHome(t)
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"root","title":"Root","spec":"s","touches":["root.txt"]},{"id":"a","title":"Predecessor","spec":"s","touches":["a.txt"],"deps":["root"]},{"id":"b","title":"needle-target","spec":"s","touches":["b.txt"],"deps":["a"]}]}`)
	var d struct {
		Counts     map[string]int
		BoardTasks []consoleRow `json:"tasks"`
		GoalRows   []consoleRow `json:"goal_tasks"`
		Sources    []struct {
			Project    string
			Tasks      []consoleRow
			GraphTasks []consoleRow `json:"graph_tasks"`
		} `json:"graph_sources"`
	}
	decodeProjectJSON(t, consoleGet(t, s, dir, "/api/project-board?q=needle-target"), &d)
	if !reflect.DeepEqual(d.Counts, map[string]int{"ready": 0, "pending": 1, "blocked": 0, "running": 0, "done": 0}) || len(d.BoardTasks) != 1 || len(d.GoalRows) != 1 || len(d.Sources) != 1 {
		t.Fatalf("search scope: %+v", d)
	}
	source := d.Sources[0]
	if len(source.Tasks) != 1 || len(source.GraphTasks) != 1 {
		t.Fatalf("direct graph context: %+v", source)
	}
	a, b := source.GraphTasks[0], source.Tasks[0]
	if a["goal"] != "g" || a["id"] != "a" || a["project"] != source.Project || a["depth"] != float64(0) || b["id"] != "b" || b["depth"] != float64(1) || d.BoardTasks[0]["depth"] != float64(1) {
		t.Fatalf("same-Goal predecessor/depth: %+v", source)
	}
	if !reflect.DeepEqual(b["links"], []any{"a"}) {
		t.Fatal("lost dependency", b)
	}
}

func checkProjectBoardSources(t *testing.T, d consoleProjectData) {
	for i, source := range d.Projects {
		if source.Error != "" || source.Counts["done"] != 2 || source.Counts["ready"]+source.Counts["pending"] != 2 {
			t.Fatal(source)
		}
		row := d.Tasks[i*2]
		if row["project"] != source.ID || row["goal"] != "g" || row["id"] != "t" || row["depth"] != float64(1) {
			t.Fatalf("task source/depth: %+v", row)
		}
		checkProjectGraph(t, d.GraphSources[i], source.ID)
		checkProjectGoalOrigins(t, d.Goals, source.ID)
	}
}

func checkProjectGoalOrigins(t *testing.T, goals []consoleRow, id string) {
	count := 0
	for _, goal := range goals {
		if goal["project"] == id {
			count++
			if goal["title"] != "Same Goal" {
				t.Fatal(goal)
			}
		}
	}
	if count != 3 {
		t.Fatalf("Goal provenance %s: %d", id, count)
	}
}

func checkProjectGraph(t *testing.T, graphSource consoleRow, id string) {
	if graphSource["project"] != id {
		t.Fatal(graphSource)
	}
	graphRows := graphSource["graph_tasks"].([]any)
	if len(graphRows) != 2 {
		t.Fatal(graphSource)
	}
	for _, raw := range graphRows {
		item := raw.(map[string]any)
		if item["project"] != id || item["id"] == "t" && item["goal"] == "g" {
			t.Fatal("mixed graph source", item)
		}
	}
}

func checkProjectBoardFilter(t *testing.T, sa *store.Store, a, id string) {
	var filtered consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board?project="+id+"&q=needle-board"), &filtered)
	if len(filtered.Tasks) != 1 || filtered.Tasks[0]["project"] != id || filtered.Counts["done"] != 0 || len(filtered.Goals) != 1 || len(filtered.GraphSources) != 1 {
		t.Fatalf("project/search filter: %+v", filtered)
	}
	graphRows := filtered.GraphSources[0]["graph_tasks"].([]any)
	if len(graphRows) != 1 || graphRows[0].(map[string]any)["goal"] != "old" {
		t.Fatal("search lost direct cross-Goal source", filtered.GraphSources)
	}
}

func checkProjectClosedDone(t *testing.T, sa *store.Store, a string) {
	var done struct {
		Rows    []consoleRow
		Total   int
		Partial bool
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?q=closed"), &done)
	if done.Total != 2 || len(done.Rows) != 2 || done.Partial {
		t.Fatal(done)
	}
	for _, row := range done.Rows {
		if row["closed"] != true || row["attempt"] != float64(1) || row["merged_commit"] != "commit" {
			t.Fatal(row)
		}
	}
}

func checkProjectBoardUnpaged(t *testing.T, s *store.Store, project string) {
	tasks := []graph.Task{}
	for i := 0; i < 60; i++ {
		tasks = append(tasks, graph.Task{GoalID: "large", ID: fmt.Sprintf("t%02d", i), Title: "unpaged", Status: graph.ReadyStatus})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "large", Title: "Large"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	var d consoleProjectData
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-board?q=unpaged"), &d)
	if len(d.Tasks) != 60 || d.Counts["ready"] != 60 {
		t.Fatal("board was paginated", d)
	}
	graphTasks := d.GraphSources[0]["tasks"].([]any)
	if len(graphTasks) != 60 {
		t.Fatal("graph was paginated", d.GraphSources)
	}
	if _, err := s.CloseGoal(context.Background(), "large", "fixture complete", "human"); err != nil {
		t.Fatal(err)
	}
}

func seedProjectBoard(t *testing.T, s *store.Store, variant int) {
	ctx := context.Background()
	for _, goal := range []string{"old", "g", "closed"} {
		tasks := []graph.Task{{GoalID: goal, ID: "t", Title: "Task", Spec: "spec", Status: graph.ReadyStatus}}
		var edges []graph.Edge
		if goal == "g" {
			tasks[0].Title = "Same Task needle-board"
			tasks = append(tasks, graph.Task{GoalID: goal, ID: "done", Title: "finished", Status: graph.ReadyStatus})
			edges = []graph.Edge{{GoalID: "g", FromGoal: "old", From: "t", To: "t"}}
			if variant == 2 {
				tasks[0].Status = graph.Pending
			}
		}
		if goal == "closed" {
			tasks = append(tasks, graph.Task{GoalID: goal, ID: "left", Title: "remaining", Status: graph.ReadyStatus})
		}
		if err := s.AddGoal(ctx, graph.Goal{ID: goal, Title: "Same Goal"}, tasks, edges); err != nil {
			t.Fatal(err)
		}
		if goal != "old" {
			id := "t"
			if goal == "g" {
				id = "done"
			}
			finishProjectTask(t, s, goal, id, time.Date(2026, 1, variant, 10, 0, 0, 0, time.UTC))
		}
	}
	if _, err := s.CloseGoal(ctx, "old", "closed source", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "closed", "remaining work", "human"); err != nil {
		t.Fatal(err)
	}
}

func finishProjectTask(t *testing.T, s *store.Store, goal, id string, at time.Time) {
	ref := graph.TaskRef{GoalID: goal, ID: id}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "commit"}} {
		task, err := s.Task(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(context.Background(), ref, tr, at); err != nil {
			t.Fatal(err)
		}
	}
}

func decodeProjectJSON(t *testing.T, text string, target any) {
	if err := json.Unmarshal([]byte(text), target); err != nil {
		t.Fatal(err, text)
	}
}

func checkProjectDataFailures(t *testing.T, home, a, b string, sa *store.Store) {
	missing := filepath.Join(t.TempDir(), "missing")
	if err := os.Mkdir(missing, 0700); err != nil {
		t.Fatal(err)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: missing}})
	var d consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	if !d.Partial || len(d.Projects) != 3 || d.Projects[2].Error == "" || len(d.Tasks) != 4 || d.Counts["done"] != 4 {
		t.Fatalf("failed external DB not exposed: %+v", d)
	}
	var list struct {
		Projects      []consoleProjectSource
		Partial       bool
		RegistryError string `json:"registry_error"`
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	if !list.Partial || len(list.Projects) != 3 || list.Projects[2].Error == "" {
		t.Fatal(list)
	}
	checkProjectPartialDone(t, a, sa)
	checkProjectProjectionFailure(t, a, b, sa)
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid")
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	if !list.Partial || list.RegistryError == "" || len(list.Projects) != 1 {
		t.Fatal(list)
	}
	checkProjectQueryErrors(t, a, b, sa)
}

func checkProjectPartialDone(t *testing.T, a string, sa *store.Store) {
	var done struct {
		Partial bool
		Total   int
		Rows    []consoleRow
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done"), &done)
	if !done.Partial || done.Total != 4 || len(done.Rows) != 4 {
		t.Fatal(done)
	}
}

func checkProjectProjectionFailure(t *testing.T, a, b string, sa *store.Store) {
	var d consoleProjectData
	// A database that passes schema validation but fails projection also remains
	// visible, without publishing half of that project's tasks.
	db, err := sql.Open("sqlite", filepath.Join(b, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE tasks SET touches='invalid' WHERE goal_id='g' AND id='t'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	if !d.Partial || d.Projects[1].Error == "" || len(d.Tasks) != 2 || d.Counts["done"] != 2 {
		t.Fatal(d)
	}
}

func checkProjectQueryErrors(t *testing.T, a, b string, sa *store.Store) {
	for _, path := range []string{
		"/api/project-board?project=" + url.QueryEscape(b),
		"/api/project-board?q=a&q=b", "/api/project-board?other=x", "/api/project-board?page=1",
		"/api/project-done?page=0", "/api/project-done?page=x", "/api/project-done?sort=bad",
		"/api/project-done?project=unknown", "/api/projects?project=a&project=b",
		"/api/project-board?q=%zz", "/api/project-done?page=9999999999999999999999999",
	} {
		r := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, r)
		if out.Code != 400 {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
	}
}

func TestConsoleProjectDonePage(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedProjectDone(t, sa, 55, 0)
	seedProjectDone(t, sb, 5, 100)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	var sources struct{ Projects []consoleProjectSource }
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &sources)
	aID, bID := sources.Projects[0].ID, sources.Projects[1].ID
	read := func(query string) projectDoneResult {
		var result projectDoneResult
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done"+query), &result)
		return result
	}
	first, second := read(""), read("?page=2")
	if !reflect.DeepEqual([]int{first.Total, len(first.Rows), second.Total, len(second.Rows), second.Page}, []int{62, 50, 62, 12, 2}) {
		t.Fatal(first.Total, len(first.Rows), second.Total, len(second.Rows))
	}
	want := []string{bID + "/z/t00", bID + "/g/t04", bID + "/g/t02", bID + "/g/t03", bID + "/g/t00", bID + "/g/t01", aID + "/z/t00", aID + "/g/t54"}
	if got := projectDoneKeys(first.Rows[:8]); !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	filtered := read("?q=needle")
	if filtered.Total != 55 || len(filtered.Rows) != 50 || filtered.Rows[0]["id"] != "t54" {
		t.Fatal(filtered)
	}
	last := read("?q=needle&page=2")
	if last.Total != 55 || len(last.Rows) != 5 {
		t.Fatal(last)
	}
	if got := projectDoneKeys(read("?project=" + bID).Rows); len(got) != 6 {
		t.Fatal(got)
	}
	if got := read("?page=9223372036854775807"); got.Total != 62 || len(got.Rows) != 0 {
		t.Fatal(got)
	}
	checkProjectDoneGroups(t, aID, bID, read)
	// Neither project registry order nor task insertion order is a tie-breaker.
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a}, {Path: b}})
	if got := read(""); !reflect.DeepEqual(projectDoneKeys(first.Rows), projectDoneKeys(got.Rows)) {
		t.Fatal("unstable ties")
	}
	checkProjectDoneInstants(t)
}

type projectDoneResult struct {
	Rows   []consoleRow
	Groups []struct {
		Project     string       `json:"project"`
		ProjectName string       `json:"project_name"`
		Goal        string       `json:"goal"`
		GoalTitle   string       `json:"goal_title"`
		Rows        []consoleRow `json:"rows"`
	}
	Total, Page int
}

func seedProjectDone(t *testing.T, s *store.Store, count, offset int) {
	for _, goal := range []string{"g", "z"} {
		n := count
		if goal == "z" {
			n = 1
		}
		tasks := []graph.Task{}
		for i := n - 1; i >= 0; i-- {
			spec := "spec"
			if offset == 0 && goal == "g" {
				spec = "needle"
			}
			tasks = append(tasks, graph.Task{GoalID: goal, ID: fmt.Sprintf("t%02d", i), Title: "Same Task", Spec: spec, Status: graph.ReadyStatus})
		}
		if err := s.AddGoal(context.Background(), graph.Goal{ID: goal, Title: "Same Goal"}, tasks, nil); err != nil {
			t.Fatal(err)
		}
		for i := n - 1; i >= 0; i-- {
			minutes := offset + i/2
			if goal == "z" {
				minutes = offset + 40
			}
			at := time.Date(2026, 1, 1, 0, minutes, 0, 0, time.UTC)
			finishProjectTask(t, s, goal, fmt.Sprintf("t%02d", i), at)
		}
	}
}

func projectDoneKeys(rows []consoleRow) []string {
	keys := []string{}
	for _, r := range rows {
		keys = append(keys, r["project"].(string)+"/"+r["goal"].(string)+"/"+r["id"].(string))
	}
	return keys
}

func checkProjectDoneGroups(t *testing.T, aID, bID string, read func(string) projectDoneResult) {
	first, second := read("?sort=goal"), read("?sort=goal&page=2")
	want := []string{}
	ids := []string{aID, bID}
	sort.Strings(ids)
	for _, id := range ids {
		n := 55
		if id == bID {
			n = 5
		}
		want = append(want, id+"/g/"+fmt.Sprintf("t%02d", n-1))
		for i := n - 3; i >= 0; i -= 2 {
			want = append(want, id+"/g/"+fmt.Sprintf("t%02d", i), id+"/g/"+fmt.Sprintf("t%02d", i+1))
		}
		want = append(want, id+"/z/t00")
	}
	got := projectDoneKeys(append(first.Rows, second.Rows...))
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	if len(second.Groups) == 0 || second.Groups[0].Project != aID || second.Groups[0].Goal != "g" {
		t.Fatal("group heading missing at page boundary", second.Groups)
	}
	for _, page := range []projectDoneResult{first, second} {
		rows := []consoleRow{}
		for _, group := range page.Groups {
			if group.GoalTitle != "Same Goal" {
				t.Fatal(group)
			}
			for _, row := range group.Rows {
				if row["project"] != group.Project || row["goal"] != group.Goal {
					t.Fatal(group)
				}
			}
			rows = append(rows, group.Rows...)
		}
		if !reflect.DeepEqual(projectDoneKeys(rows), projectDoneKeys(page.Rows)) {
			t.Fatal("groups lost rows")
		}
	}
}

func checkProjectDoneInstants(t *testing.T) {
	row := func(id, at string) consoleRow {
		return consoleRow{"project": "p", "goal": "g", "id": id, "updated_at": at}
	}
	a := row("a", "2026-01-01T10:00:00+09:00")
	b := row("b", "2026-01-01T02:00:00Z")
	if !consoleProjectDoneLess(b, a, false) {
		t.Fatal("compared timestamp spelling instead of instant")
	}
	b["updated_at"] = "2026-01-01T01:00:00Z"
	if !consoleProjectDoneLess(a, b, false) || consoleProjectDoneLess(b, a, false) {
		t.Fatal("timestamp ties not keyed")
	}
}
