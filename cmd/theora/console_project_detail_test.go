package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleProjectDetail(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedProjectDetail(t, sa, "source-A")
	seedProjectDetail(t, sb, "source-B")
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sources := consoleProjectSources(a).Sources
	if len(sources) != 2 {
		t.Fatal(sources)
	}
	beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
	h := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	for _, selection := range []struct{ query, want, absent string }{
		{"", "source-A", "source-B"},
		{"project=" + sources[0].ID, "source-A", "source-B"},
		{"project=" + sources[1].ID, "source-B", "source-A"},
	} {
		for _, path := range []string{"/api/task/g/t", "/api/goal/g", "/api/log/g/t", "/log/g/t", "/api/log/g/t?event=1", "/api/log/g/t?attempt=1&run=1&after=0", "/log/g/t?attempt=1&run=1"} {
			address := detailAddress(path, selection.query)
			out := projectRequest(h, "GET", address, "", "")
			if out.Code != 200 || !strings.Contains(out.Body.String(), selection.want) || strings.Contains(out.Body.String(), selection.absent) {
				t.Fatalf("%s: %d %s", address, out.Code, out.Body)
			}
		}
	}
	checkProjectDetailQueries(t, h, sources[1].ID, b)
	if projectDBImage(t, a) != beforeA || projectDBImage(t, b) != beforeB {
		t.Fatal("detail reads modified a database")
	}
	// A registered but unavailable source must fail, not use the current DB.
	missing := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: missing}})
	id := consoleProjectSources(a).Sources[1].ID
	out := projectRequest(h, "GET", "/api/task/g/t?project="+id, "", "")
	if out.Code != 500 || strings.Contains(out.Body.String(), "source-A") {
		t.Fatal(out.Code, out.Body)
	}
	if _, err := os.Stat(filepath.Join(missing, ".theora", "data", "core.sqlite3")); !os.IsNotExist(err) {
		t.Fatal("missing external database was created", err)
	}
}

func seedProjectDetail(t *testing.T, s *store.Store, marker string) {
	err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: marker, Spec: marker, Design: marker}, []graph.Task{{GoalID: "g", ID: "t", Title: marker, Spec: marker, Status: graph.ReadyStatus}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := seedRun(t, s, "implement", 1)
	if id != 1 {
		t.Fatal("fixture must overlap run and event IDs across sources", id)
	}
	if err := s.AppendEvent(context.Background(), id, "note", `{"message":"`+marker+`"}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}

func detailAddress(path, query string) string {
	if query == "" {
		return path
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	return path + separator + query
}

func projectRequest(h http.Handler, method, path, media, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost:1234"+path, strings.NewReader(body))
	if media != "" {
		r.Header.Set("Content-Type", media)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}

func checkProjectDetailQueries(t *testing.T, h http.Handler, id, path string) {
	for _, resource := range []string{"/api/task/g/t", "/api/goal/g", "/api/log/g/t", "/log/g/t", "/api/log/g/t?event=1"} {
		for _, query := range []string{"project=unknown", "project=" + url.QueryEscape(path), "project=" + id + "&project=" + id, "project=" + id + "&other=x", "project=" + id + "&other=x&other=y", "project=" + id + "&bad=%zz", "project=" + id + ";other=x"} {
			address := detailAddress(resource, query)
			out := projectRequest(h, "GET", address, "", "")
			if out.Code != 400 {
				t.Fatalf("%s: %d %s", address, out.Code, out.Body)
			}
		}
	}
	for _, resource := range []string{"/api/log/g/t", "/log/g/t"} {
		for _, query := range []string{"attempt=1&attempt=1", "run=1&run=1", "attempt=0", "run=bad", "after=1&after=2", "event=1&event=1", "event=1&run=1", "after=-1"} {
			address := detailAddress(resource, "project="+id+"&"+query)
			if out := projectRequest(h, "GET", address, "", ""); out.Code != 400 {
				t.Fatalf("%s: %d %s", address, out.Code, out.Body)
			}
		}
	}
}

// Capture schema and every table, including events and operational state. This
// catches writes outside the selected task as well as task status changes.
func projectDBImage(t *testing.T, project string) string {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	image := map[string][][]any{"schema": projectDBRows(t, db, "SELECT * FROM sqlite_schema ORDER BY name")}
	tables := projectDBRows(t, db, "SELECT name FROM sqlite_schema WHERE type='table' ORDER BY name")
	for _, row := range tables {
		name := row[0].(string)
		image[name] = projectDBRows(t, db, `SELECT * FROM "`+strings.ReplaceAll(name, `"`, `""`)+`" ORDER BY rowid`)
	}
	data, err := json.Marshal(image)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func projectDBRows(t *testing.T, db *sql.DB, query string) [][]any {
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	result := [][]any{}
	for rows.Next() {
		values, pointers := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		result = append(result, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestConsoleProjectWriteScope(t *testing.T) {
	home := projectHome(t)
	for _, explicit := range []bool{false, true} {
		for _, action := range []string{"answer", "retry", "tell", "grant", "close"} {
			t.Run(fmt.Sprintf("form/%s/explicit=%t", action, explicit), func(t *testing.T) {
				checkProjectFormScope(t, home, action, explicit)
			})
		}
		t.Run(fmt.Sprintf("json/explicit=%t", explicit), func(t *testing.T) {
			checkProjectJSONScope(t, home, explicit)
		})
	}
}

func checkProjectFormScope(t *testing.T, home, action string, explicit bool) {
	state := map[string]string{"answer": "question", "retry": "blocked", "tell": "running", "close": "ready"}[action]
	var a string
	var sa *store.Store
	if action == "grant" {
		a, sa = projectStore(t)
		ref := seedTask(t, sa)
		taskBudgetBlock(t, sa, ref)
	} else {
		a, sa = uiPostStore(t, state)
	}
	b, sb := projectStore(t)
	seedTask(t, sb)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sources := consoleProjectSources(a).Sources
	h := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	path := "/task/" + action
	form := url.Values{"task": {"g/t"}}
	switch action {
	case "answer", "tell":
		form.Set("text", "scope-action")
	case "grant":
		form.Set("reason", "scope-action")
	case "close":
		path, form = "/goal/close", url.Values{"goal": {"g"}, "reason": {"scope-action"}}
	}
	media, body := "application/x-www-form-urlencoded", form.Encode()
	checkProjectWriteRejected(t, h, a, b, path, media, body, sources)
	query := ""
	if explicit {
		query = "project=" + sources[0].ID
	}
	beforeB := projectDBImage(t, b)
	out := projectRequest(h, "POST", detailAddress(path, query), media, body)
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	task, err := sa.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "t"})
	want := graph.ReadyStatus
	if action == "tell" {
		want = graph.Running
	} else if action == "close" {
		want = graph.Blocked
	}
	if err != nil || task.Status != want {
		t.Fatal(task, err)
	}
	events, err := sa.Events(context.Background(), 1)
	if err != nil || len(events) == 0 || !strings.Contains(events[len(events)-1].Payload, `"by":"human"`) {
		t.Fatal("current action not durably recorded", events, err)
	}
	if projectDBImage(t, b) != beforeB {
		t.Fatal("current write changed external database")
	}
}

func checkProjectWriteRejected(t *testing.T, h http.Handler, a, b, path, media, body string, sources []consoleProjectSource) {
	beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
	for _, selection := range []struct {
		query string
		code  int
	}{
		{"project=" + sources[1].ID, 403},
		{"project=unknown", 400},
		{"project=" + sources[0].ID + "&project=" + sources[1].ID, 400},
		{"project=" + sources[0].ID + "&other=x", 400},
		{"project=" + sources[0].ID + "&bad=%zz", 400},
	} {
		out := projectRequest(h, "POST", detailAddress(path, selection.query), media, body)
		if out.Code != selection.code {
			t.Fatalf("%s?%s: %d %s", path, selection.query, out.Code, out.Body)
		}
		if projectDBImage(t, a) != beforeA || projectDBImage(t, b) != beforeB {
			t.Fatalf("rejected %s changed a database", path)
		}
	}
}

func checkProjectJSONScope(t *testing.T, home string, explicit bool) {
	a, sa, c, h := writeConsole(t)
	b, sb := projectStore(t)
	seedTask(t, sa)
	seedTask(t, sb)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sources := consoleProjectSources(a).Sources
	path := filepath.Join(a, ".theora", "config", "theora.json")
	configBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c.wakeSettings = func(string) {}
	query := ""
	if explicit {
		query = "project=" + sources[0].ID
	}
	for _, request := range []struct{ path, body string }{
		{"/run/goal", `{"goal":"g","action":"stop"}`},
		{"/settings/limits", `{"max_parallel_tasks":2}`},
		{"/goal/add", `{"id":"added","title":"Added","spec":"spec","tasks":[{"id":"t","title":"Task","spec":"spec","touches":["t.txt"]}]}`},
	} {
		beforeB := projectDBImage(t, b)
		checkProjectWriteRejected(t, h, a, b, request.path, "application/json", request.body, sources)
		if request.path == "/settings/limits" {
			data, err := os.ReadFile(path)
			if err != nil || !reflect.DeepEqual(configBefore, data) {
				t.Fatal("rejected request changed settings", err)
			}
		}
		out := projectRequest(h, "POST", detailAddress(request.path, query), "application/json", request.body)
		if out.Code != 200 {
			t.Fatal(request.path, out.Code, out.Body)
		}
		if projectDBImage(t, b) != beforeB {
			t.Fatal("JSON write changed external database")
		}
	}
	goal, err := sa.Goal(context.Background(), "g")
	if err != nil || !goal.Stopped {
		t.Fatal("current Goal stop was not persisted", goal, err)
	}
	if _, err := sa.Goal(context.Background(), "added"); err != nil {
		t.Fatal("current Goal add was not persisted", err)
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Limits.MaxParallelTasks != 2 {
		t.Fatal("current settings were not persisted", cfg, err)
	}
}
