package main

import (
	"bufio"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/graph"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseScreenBaseFirst(t *testing.T) {
	project, s := projectStore(t)
	ref := seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(t.Context(), id, "note", `{"question":"before"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	signals := screenSignals(project)
	events := openScreen(t, signals, project, "")
	base := nextScreen(t, events)
	if base.event != "base" {
		t.Fatal(base)
	}
	sources := base.data["sources"].([]any)
	source := sources[0].(map[string]any)
	if len(sources) != 1 || source["after"] != float64(1) || source["snapshot"] == nil {
		t.Fatal(base)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	signals.change(project, []string{"tasks"})
	if row := screenFind(t, screenBatch(t, events), "rows"); row.data["project"] != source["project"] {
		t.Fatal(row)
	}

	again := openScreen(t, signals, project, "")
	base = nextScreen(t, again)
	task := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)["tasks"].([]any)[0].(map[string]any)
	if task["status"] != "running" {
		t.Fatal(task)
	}
}

func caseScreenRemovedKeys(t *testing.T) {
	old := consoleRow{"tasks": []consoleRow{{"goal": "g", "id": "a"}, {"goal": "g", "id": "b"}}, "goals": []consoleRow{{"id": "g"}}}
	next := consoleRow{"tasks": []consoleRow{{"goal": "g", "id": "b"}}, "goals": []consoleRow{}}
	got := screenRows(old, next)
	want := consoleRow{"removed": consoleRow{"tasks": []consoleRow{{"goal": "g", "id": "a"}}, "goals": []consoleRow{{"goal": nil, "id": "g"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func caseScreenRowsOnlyChanged(t *testing.T) {
	project, s := projectStore(t)
	tasks := []graph.Task{{GoalID: "g", ID: "a", Status: graph.ReadyStatus}, {GoalID: "g", ID: "b", Status: graph.ReadyStatus}}
	if err := s.AddGoal(t.Context(), graph.Goal{ID: "g"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	signals := screenSignals(project)
	events := openScreen(t, signals, project, "")
	if event := nextScreen(t, events); event.event != "base" {
		t.Fatal(event)
	}
	transitionTask(t, s, graph.TaskRef{GoalID: "g", ID: "a"}, graph.Event{Kind: graph.AttemptStarted})
	signals.hub.commit(filepath.Join(project, ".theora", "data", "core.sqlite3"), []string{"tasks"})
	batch := screenBatch(t, events)
	rows := screenFind(t, batch, "rows").data
	changed := rows["tasks"].([]any)
	if len(changed) != 1 || changed[0].(map[string]any)["id"] != "a" {
		t.Fatal(rows)
	}
	counts := rows["counts"].(map[string]any)
	if counts["running"] != float64(1) || counts["ready"] != float64(1) {
		t.Fatal(rows)
	}
	if len(rows) != 4 || len(rows["goal_tasks"].([]any)) != 1 {
		t.Fatal("unchanged data sent", rows)
	}
	signals.change(project, []string{"tasks"})
	for _, event := range screenBatch(t, events) {
		if event.event == "rows" {
			t.Fatal("unchanged rows", event)
		}
	}
}

func nextScreen(t *testing.T, events <-chan screenWire) screenWire {
	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("screen stream closed")
		}
		return event
	case <-contractContext(t).Done():
		t.Fatal("screen event timeout")
	}
	return screenWire{}
}

func openScreen(t *testing.T, s *consoleSignals, project, query string) <-chan screenWire {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.projectStream(w, r, project) }))
	ctx, cancel := context.WithCancel(t.Context())
	request, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	t.Cleanup(func() { cancel(); response.Body.Close(); server.Close() })
	events := make(chan screenWire, 100)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(response.Body)
		scanner.Buffer(make([]byte, 4096), 8<<20)
		message := screenWire{}
		for scanner.Scan() {
			text := scanner.Text()
			switch {
			case strings.HasPrefix(text, "event: "):
				message.event = strings.TrimPrefix(text, "event: ")
			case strings.HasPrefix(text, "data: "):
				message.raw = strings.TrimPrefix(text, "data: ")
				if err := json.Unmarshal([]byte(message.raw), &message.data); err != nil {
					t.Error(err)
					return
				}
			case text == "" && message.event != "":
				select {
				case events <- message:
				case <-ctx.Done():
					return
				}
				message = screenWire{}
			}
		}
	}()
	return events
}

func screenBatch(t *testing.T, events <-chan screenWire) []screenWire {
	batch := []screenWire{}
	for {
		event := nextScreen(t, events)
		if event.event == "tables" {
			return append(batch, event)
		}
		if event.event != "changed" && event.event != "engine" {
			batch = append(batch, event)
		}
	}
}

func screenFind(t *testing.T, batch []screenWire, kind string) screenWire {
	for _, event := range batch {
		if event.event == kind {
			return event
		}
	}
	t.Fatalf("missing %s in %+v", kind, batch)
	return screenWire{}
}

func screenSignals(project string) *consoleSignals {
	s := newConsoleSignals()
	s.hub = &changeHub{project: project, signals: s, sources: consoleProjectSources(project)}
	return s
}

type screenWire struct {
	event, raw string
	data       consoleRow
}

func caseScreenProjectEngine(t *testing.T) {
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	signals := screenSignals(a)
	id := consoleProjectSources(a).Sources[1].ID
	events := openScreen(t, signals, a, "?project="+id)
	base := nextScreen(t, events)
	foreign := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	if foreign["engine"].(map[string]any)["state"] != "stopped" {
		t.Fatal(base)
	}
	readyConsoleExecution(t, b)
	signals.change(b, []string{"run.state"})
	changed := screenFind(t, screenBatch(t, events), "rows")
	if changed.data["project"] != id || changed.data["engine"].(map[string]any)["state"] != "running" {
		t.Fatal(changed)
	}
	current := nextScreen(t, openScreen(t, signals, a, ""))
	own := current.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	if own["engine"].(map[string]any)["state"] != "stopped" {
		t.Fatal(current)
	}
	for key := range own {
		if _, ok := foreign[key]; !ok {
			t.Fatalf("foreign base missing %s", key)
		}
	}
}
