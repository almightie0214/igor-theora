package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type screenWire struct {
	event, raw string
	data       consoleRow
}

func screenSignals(project string) *consoleSignals {
	s := newConsoleSignals()
	s.hub = &changeHub{project: project, signals: s, sources: consoleProjectSources(project)}
	return s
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

func nextScreen(t *testing.T, events <-chan screenWire) screenWire {
	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("screen stream closed")
		}
		return event
	case <-time.After(15 * time.Second):
		t.Fatal("screen event timeout")
	}
	return screenWire{}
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

func TestScreenRowsOnlyChanged(t *testing.T) {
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
	if len(rows) != 4 || len(rows["goal_tasks"].([]any)) != 1 { // project, Task delta in both views, and counts only
		t.Fatal("unchanged data sent", rows)
	}
	signals.change(project, []string{"tasks"})
	for _, event := range screenBatch(t, events) {
		if event.event == "rows" {
			t.Fatal("unchanged rows", event)
		}
	}
}

func TestScreenRowsFromNotes(t *testing.T) {
	project, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	signals := screenSignals(project)
	events := openScreen(t, signals, project, "")
	nextScreen(t, events)
	id, err := s.StartRun(t.Context(), store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Stage: "merge", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	signals.change(project, []string{"runs"})
	screenBatch(t, events)
	if err := s.AppendEvent(t.Context(), id, "note", `{"issue_close_failed":6}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	signals.change(project, []string{"events"})
	rows := screenFind(t, screenBatch(t, events), "rows").data
	goals := rows["goals"].([]any)
	if len(goals) != 1 || !strings.Contains(goals[0].(map[string]any)["issue_close_failed"].(string), "#6") {
		t.Fatal(rows)
	}
	// Once blocked, a note alone can hand the question to the human inbox.
	if err := s.FinishRun(t.Context(), id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "choose?", MaxAttempts: 1})
	signals.change(project, []string{"tasks", "runs"})
	screenBatch(t, events)
	if err := s.AppendEvent(t.Context(), id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	signals.change(project, []string{"events"})
	rows = screenFind(t, screenBatch(t, events), "rows").data
	if len(rows["inbox"].([]any)) == 0 {
		t.Fatal(rows)
	}
}

func TestScreenLogEntries(t *testing.T) {
	project, s := projectStore(t)
	seedTask(t, s)
	signals := screenSignals(project)
	events := openScreen(t, signals, project, "")
	nextScreen(t, events)
	id := seedRun(t, s, "implement", 1)
	signals.change(project, []string{"runs"})
	log := screenFind(t, screenBatch(t, events), "log")
	runs := log.data["runs"].([]any)
	if len(runs) != 1 || runs[0].(map[string]any)["open"] != true || len(runs[0].(map[string]any)["events"].([]any)) != 0 {
		t.Fatal(log)
	}
	payloads := []string{`{"Model":"model","Items":[{"text":"SECRET request body"},{},{}]}`, `{"name":"read_file","call_id":"call","arguments":"{\"path\":\"a.go\"}"}`, `{"output":"ok","call_id":"call"}`}
	for i, kind := range []string{"model_request", "tool_call", "tool_result"} {
		if err := s.AppendEvent(t.Context(), id, kind, payloads[i], time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	signals.change(project, []string{"events"})
	log = screenFind(t, screenBatch(t, events), "log")
	if strings.Contains(log.raw, "SECRET") || strings.Contains(log.raw, "Items") || strings.Contains(log.raw, "payload") {
		t.Fatal(log.raw)
	}
	expected := consoleGet(t, s, project, "/api/log/g/t")
	actual, _ := json.Marshal(log.data["runs"])
	var want any
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(log.data["runs"], want) {
		t.Fatalf("push %s\nAPI %s", actual, expected)
	}
	lines := log.data["runs"].([]any)[0].(map[string]any)["events"].([]any)
	if len(lines) != 3 {
		t.Fatal(lines)
	}
	for i, line := range lines {
		if line.(map[string]any)["seq"] != float64(i+1) {
			t.Fatal(lines)
		}
	}
	checkScreenLogFinish(t, signals, s, project, id, events)
}

func checkScreenLogFinish(t *testing.T, signals *consoleSignals, s *store.Store, project string, id int64, events <-chan screenWire) {
	if err := s.FinishRun(t.Context(), id, "succeeded", "", `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	signals.change(project, []string{"runs"})
	log := screenFind(t, screenBatch(t, events), "log")
	run := log.data["runs"].([]any)[0].(map[string]any)
	if run["open"] != false || !strings.Contains(run["header"].(string), "succeeded") || len(run["events"].([]any)) != 0 {
		t.Fatal(log)
	}
}

func TestScreenBaseFirst(t *testing.T) {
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
	// Reconnection always obtains a fresh base, not the previous connection's cache.
	again := openScreen(t, signals, project, "")
	base = nextScreen(t, again)
	task := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)["tasks"].([]any)[0].(map[string]any)
	if task["status"] != "running" {
		t.Fatal(task)
	}
}

func TestScreenBaseDuringWrite(t *testing.T) {
	project, s := projectStore(t)
	ref := seedTask(t, s)
	signals := screenSignals(project)
	registry := consoleProjectSources(project)
	src := signals.screenSource(registry, registry.Sources[0])
	t.Cleanup(func() { signals.screenRemove(src, nil) })
	loaded, release := make(chan struct{}), make(chan struct{})
	load := src.load
	first := true
	src.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
		view, err := load(ctx, last, tables)
		if first {
			first = false
			close(loaded)
			<-release
		}
		return view, err
	}
	go func() {
		<-loaded
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		signals.change(project, []string{"tasks"})
		close(release)
	}()
	events := openScreen(t, signals, project, "")
	base := nextScreen(t, events)
	if base.event != "base" {
		t.Fatal(base)
	}
	old := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)["tasks"].([]any)[0].(map[string]any)
	if old["status"] == "running" {
		t.Fatal("base did not hold the earlier read", old)
	}
	rows := screenFind(t, screenBatch(t, events), "rows").data["tasks"].([]any)
	if rows[0].(map[string]any)["status"] != "running" {
		t.Fatal(rows)
	}
}

func TestScreenOtherSourceRows(t *testing.T) {
	a, _, b, _, id, _, _ := consoleExecutionFixture(t)
	signals := screenSignals(a)
	stop, err := openChangeHub(signals.hub.receive)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	events := openScreen(t, signals, a, "?project="+id)
	base := nextScreen(t, events)
	if base.event != "base" {
		t.Fatal(base)
	}
	hubCommand(t, "--project", b, "goal", "close", "g", "screen test")
	rows := screenFind(t, screenBatch(t, events), "rows")
	if rows.data["project"] != id || len(rows.data["goals"].([]any)) != 1 {
		t.Fatal(rows)
	}
	if rows.data["engine"] != nil || rows.data["inbox"] != nil {
		t.Fatal("external operational state read", rows)
	}
}

func TestScreenProjectTables(t *testing.T) {
	projectHome(t)
	project, _ := projectStore(t)
	signals := newConsoleSignals()
	stop, err := startChangeHub(t.Context(), project, signals)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	events := openScreen(t, signals, project, "")
	nextScreen(t, events)
	added := projectRepo(t, true)
	hubCommand(t, "project", "add", added)
	batch := screenBatch(t, events)
	tables := screenFind(t, batch, "tables").data
	registry := consoleProjectSources(project)
	if tables["project"] != registry.Sources[1].ID || !reflect.DeepEqual(tables["tables"], []any{"projects"}) {
		t.Fatal(tables)
	}
}

func TestScreenRebuildFailureClosesStream(t *testing.T) {
	project, _ := projectStore(t)
	signals := screenSignals(project)
	events := openScreen(t, signals, project, "")
	nextScreen(t, events)
	signals.mu.Lock()
	var src *screenSource
	for _, item := range signals.screens {
		src = item
	}
	signals.mu.Unlock()
	src.read.Lock()
	src.load = func(context.Context, screenView, []string) (screenView, error) {
		return screenView{}, fmt.Errorf("read board: %w", store.ErrExecutionGeneration)
	}
	src.read.Unlock()
	signals.change(project, []string{"tasks"})
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-timer.C:
			t.Fatal("failed read left stream open")
		}
	}
}

func TestScreenBaseFailureAllowsReconnect(t *testing.T) {
	project, _ := projectStore(t)
	signals := screenSignals(project)
	registry := consoleProjectSources(project)
	src := signals.screenSource(registry, registry.Sources[0])
	src.load = func(context.Context, screenView, []string) (screenView, error) {
		return screenView{}, fmt.Errorf("read board: %w", store.ErrExecutionGeneration)
	}
	response := httptest.NewRecorder()
	signals.projectStream(response, httptest.NewRequest("GET", "/events", nil), project)
	// EventSource retries a closed 200 event stream, but stops on HTTP 500.
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("base failure stopped reconnect: status=%d headers=%v", response.Code, response.Header())
	}
	if strings.Contains(response.Body.String(), "event:") {
		t.Fatal("failed base sent an event", response.Body.String())
	}
	signals.screenRemove(src, nil) // The old subscriber has now finished closing.
	events := openScreen(t, signals, project, "")
	if base := nextScreen(t, events); base.event != "base" {
		t.Fatal(base)
	}
}

func TestScreenRowsRebuildOnceAfterBusy(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered, release, done := make(chan struct{}, 3), make(chan struct{}), make(chan struct{})
	calls := 0
	src := &screenSource{ctx: ctx, feeds: map[*screenFeed]bool{}, last: screenView{data: consoleRow{}}}
	src.load = func(context.Context, screenView, []string) (screenView, error) {
		calls++
		entered <- struct{}{}
		if calls == 1 {
			<-release
		} else {
			close(done)
		}
		return screenView{data: consoleRow{}}, nil
	}
	src.notice([]string{"tasks"})
	awaitSignal(t, entered)
	for _, table := range []string{"runs", "events", "goals"} {
		src.notice([]string{table})
	}
	close(release)
	awaitSignal(t, done)
	// Join the source's reader, then verify the worker consumed all pending work.
	src.read.Lock()
	src.read.Unlock()
	src.mu.Lock()
	pending := len(src.pending)
	src.mu.Unlock()
	if calls != 2 || pending != 0 {
		t.Fatalf("calls=%d pending=%d", calls, pending)
	}
}

func TestScreenRemovedKeys(t *testing.T) {
	old := consoleRow{"tasks": []consoleRow{{"goal": "g", "id": "a"}, {"goal": "g", "id": "b"}}, "goals": []consoleRow{{"id": "g"}}}
	next := consoleRow{"tasks": []consoleRow{{"goal": "g", "id": "b"}}, "goals": []consoleRow{}}
	got := screenRows(old, next)
	want := consoleRow{"removed": consoleRow{"tasks": []consoleRow{{"goal": "g", "id": "a"}}, "goals": []consoleRow{{"goal": nil, "id": "g"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestScreenSummaryMatchesLog(t *testing.T) {
	_, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	cases := []struct{ kind, payload string }{
		{"model_request", `{"Model":"m","Effort":"high","Keep":3,"Append":[{"item":{"text":"private"}},{"response":1,"index":0}]}`},
		{"model_response", `{"Provider":"p","Model":"m","Account":"account","Usage":{"Input":12345,"CachedInput":10000,"Output":100},"Items":[{"type":"reasoning","encrypted_content":"SECRET"},{"type":"function_call","arguments":"SECRET"},{"type":"message","content":[{"text":"hello"},{"text":" there\\nnext"}]}]}`},
		{"model_response", fmt.Sprintf(`{"Items":[{"type":"message","content":[{"text":%q}]}]}`, strings.Repeat("한😀", 100))},
		{"model_response", `{"Items":null}`},
	}
	for _, tc := range cases {
		if err := s.AppendEvent(t.Context(), id, tc.kind, tc.payload, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.ScreenEvents(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range events {
		original := event
		original.Payload = cases[i].payload
		if got, want := consoleEvent(event), consoleEvent(original); !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d push=%+v API=%+v", i, got, want)
		}
		if strings.Contains(event.Payload, "SECRET") {
			t.Fatal("unused model body loaded", event.Payload)
		}
	}
}

func TestScreenRunOrder(t *testing.T) {
	next := screenView{runs: []store.Run{{ID: 1, GoalID: "g", TaskID: "t", Status: "running"}, {ID: 2, GoalID: "g", TaskID: "t", Status: "succeeded"}}}
	messages := screenLogs("source", screenView{}, next)
	rows := messages[0].data.(consoleRow)["runs"].([]consoleRow)
	if got := []any{rows[0]["run"], rows[1]["run"]}; !reflect.DeepEqual(got, []any{int64(2), int64(1)}) {
		t.Fatal(got)
	}
}

func TestScreenLogGateRelation(t *testing.T) {
	old := screenView{runs: []store.Run{{ID: 1, GoalID: "g", TaskID: "t", Stage: "merge", Attempt: 1}}}
	next := screenView{runs: append(append([]store.Run{}, old.runs...), store.Run{ID: 2, GoalID: "g", TaskID: "t", Stage: "gate", Attempt: 1, Worktree: filepath.Join("tree", "integration"), Status: "running"})}
	messages := screenLogs("source", old, next)
	if len(messages) != 1 {
		t.Fatal(messages)
	}
	rows := messages[0].data.(consoleRow)["runs"].([]consoleRow)
	if len(rows) != 1 || rows[0]["run"] != int64(1) || len(rows[0]["gates"].([]consoleRow)) != 1 {
		t.Fatal(rows)
	}
}
