package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleExecutionEvidence(t *testing.T) func(string, ...any) {
	path := filepath.Join("..", "..", ".theora", "evidence", "execution-api", strings.ReplaceAll(t.Name(), "/", "-")+".txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := fmt.Fprintf(file, "failed=%t\n", t.Failed()); err != nil {
			t.Error(err)
		}
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := fmt.Fprintf(file, "%s; %s/%s %s; temporary projects under .theora/tmp; isolated home; fake parent/provider; dynamic loopback ports only\n", t.Name(), runtime.GOOS, runtime.GOARCH, runtime.Version()); err != nil {
		t.Fatal(err)
	}
	return func(format string, args ...any) {
		t.Logf(format, args...)
		if _, err := fmt.Fprintf(file, format+"\n", args...); err != nil {
			t.Fatal(err)
		}
	}
}

func consoleExecutionFixture(t *testing.T) (string, *store.Store, string, *store.Store, string, *consoleControl, http.Handler) {
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	seedConsoleExecution(t, a, sa)
	seedConsoleExecution(t, b, sb)
	if err := sa.AddGoal(context.Background(), graph.Goal{ID: "foreign"}, []graph.Task{{GoalID: "foreign", ID: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	id := consoleProjectSources(a).Sources[1].ID
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), a, "127.0.0.1:1", signals)
	c.executable = func() (string, error) { return "fixture.exe", nil }
	c.support = func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}
	c.start = func(string, []string, string, string) (int, func() error, error) {
		return 0, nil, errors.New("unexpected launch")
	}
	return a, sa, b, sb, id, c, uiHandlerControl(sa, a, "127.0.0.1:1234", c.wake, signals, c)
}

func seedConsoleExecution(t *testing.T, project string, s *store.Store) {
	ctx := context.Background()
	tasks := []graph.Task{{GoalID: "g", ID: "a", Title: "first", Spec: "write a", Touches: []string{"a.txt"}, Status: graph.ReadyStatus},
		{GoalID: "g", ID: "b", Title: "second", Spec: "write b", Touches: []string{"b.txt"}, Status: graph.Pending},
		{GoalID: "g", ID: "done", Status: graph.ReadyStatus}}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g"}, tasks, []graph.Edge{{GoalID: "g", From: "a", To: "b"}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE tasks SET status='done',merged_commit='fixture' WHERE goal_id='g' AND id='done'`)
	if err = errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "other"}, []graph.Task{{GoalID: "other", ID: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "closed"}, []graph.Task{{GoalID: "closed", ID: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "closed", "withdrawn", "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "theora-compare-test"}, []graph.Task{{GoalID: "theora-compare-test", ID: "arm", Compare: `{"pair":1}`, Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
}

func readyConsoleExecution(t *testing.T, project string) <-chan struct{} {
	if err := writeParentState(project, parentState{PID: os.Getpid(), ExecutionContract: 1}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(project, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	address, accepted := quotaListener(t)
	data, err := json.Marshal(executionEndpoint{Project: project, PID: os.Getpid(), Address: address})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, runtimePath(project, "execution.json"), string(data))
	return accepted
}

func executionBody(id, scope, action, target string, generation int64) string {
	data, _ := json.Marshal(map[string]any{"project": id, "scope": scope, "action": action, "target": target, "expected_generation": generation})
	return string(data)
}

func selectedConsoleExecution(t *testing.T, s *store.Store, keys ...string) {
	chosen := make(map[string]bool)
	for _, key := range keys {
		chosen[key] = true
	}
	tasks, err := s.Tasks(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
		key := task.GoalID + "/" + task.ID
		if err != nil || state.Selected != chosen[key] {
			t.Fatalf("%s: %+v %v; want selection %v", key, state, err, chosen)
		}
		if task.Attempt != 0 {
			t.Fatal("API created an attempt", task)
		}
	}
}

func TestConsoleExecutionScope(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, b, sb, id, _, h := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, b)
	readyConsoleExecution(t, a)
	beforeA := projectDBImage(t, a)
	for _, tc := range []struct {
		scope, action, target, extra string
		generation                   int64
		keys                         []string
	}{
		{"task", "start", "g/b", "", 0, []string{"g/a", "g/b"}},
		{"task", "stop", "g/b", "", 1, []string{"g/a"}},
		{"project", "auto", "", `,"enabled":true`, 2, []string{"g/a"}},
		{"project", "stop", "", "", 3, nil},
		{"project", "start", "", "", 4, []string{"g/a", "g/b", "other/a"}},
		{"goal", "stop", "g", "", 5, []string{"other/a"}},
	} {
		body := executionBody(id, tc.scope, tc.action, tc.target, tc.generation)
		body = strings.TrimSuffix(body, "}") + tc.extra + "}"
		out := projectRequest(h, "POST", "/execution?project="+id, "application/json", body)
		log("%s -> HTTP %d %s", body, out.Code, out.Body.String())
		if out.Code != 200 || !strings.Contains(out.Body.String(), `"accepted":true`) {
			t.Fatal(out.Code, out.Body)
		}
		awaitSignal(t, wake)
		selectedConsoleExecution(t, sb, tc.keys...)
		if projectDBImage(t, a) != beforeA {
			t.Fatal("external command changed same-ID current project")
		}
	}
	control, err := sb.ExecutionControl(context.Background())
	if err != nil || control.Generation != 6 || control.AutoStart {
		t.Fatal(control, err)
	}
	checkConsoleExecutionRejections(t, h, a, b, id, log)
	currentID := consoleProjectSources(a).Sources[0].ID
	out := projectRequest(h, "POST", "/execution", "application/json", executionBody(currentID, "task", "start", "g/a", 0))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	selectedConsoleExecution(t, sa, "g/a")
	selectedConsoleExecution(t, sb, "other/a")
	setEndpointContract(t, b, 0)
	beforeB := projectDBImage(t, b)
	out = projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "project", "start", "", 6))
	if out.Code != 503 || projectDBImage(t, b) != beforeB {
		t.Fatal("contract 0 must be unavailable without writes", out.Code, out.Body)
	}
	log("registered source isolation; strict invalid/terminal/foreign/comparison refusal; Host/Origin; contract 0 unavailable: verified")
}

func checkConsoleExecutionRejections(t *testing.T, h http.Handler, a, b, id string, log func(string, ...any)) {
	valid := executionBody(id, "task", "start", "g/a", 6)
	for _, tc := range []struct {
		scope, action, target string
		want                  int
	}{
		{"bad", "start", "g/a", 400}, {"task", "bad", "g/a", 400}, {"task", "auto", "g/a", 400},
		{"goal", "start", "g/a", 400}, {"project", "start", "g", 400}, {"task", "stop", "missing/a", 400}, {"task", "start", "foreign/a", 400},
		{"task", "start", "g/done", 409}, {"goal", "start", "closed", 409},
		{"task", "start", "theora-compare-test/arm", 400}, {"task", "stop", "theora-design/chat", 400},
	} {
		body := executionBody(id, tc.scope, tc.action, tc.target, 6)
		assertExecutionRejected(t, h, a, b, "/execution", body, tc.want, log)
	}
	for _, body := range []string{
		`{}`, executionBody("", "project", "start", "", 6), executionBody("unknown", "project", "start", "", 6), executionBody(b, "project", "start", "", 6),
		strings.Replace(valid, `"expected_generation":6`, `"expected_generation":null`, 1),
		strings.Replace(valid, `"expected_generation":6`, `"expected_generation":-1`, 1),
		strings.Replace(valid, `"expected_generation":6`, `"expected_generation":1.5`, 1),
		strings.TrimSuffix(valid, "}") + `,"expected_generation":6}`, strings.TrimSuffix(valid, "}") + `,"path":"anything"}`,
		strings.Replace(valid, `"project"`, `"Project"`, 1), strings.Replace(valid, `"target":"g/a"`, `"target":null`, 1),
		valid + ` {}`, strings.TrimSuffix(valid, "}") + `,"enabled":false}`, strings.TrimSuffix(valid, "}") + `,"enabled":null}`,
	} {
		assertExecutionRejected(t, h, a, b, "/execution", body, 400, log)
	}
	assertExecutionRejected(t, h, a, b, "/execution", executionBody(id, "task", "start", "g/a", 0), 409, log)
	for _, query := range []string{"project=", "project=unknown", "project=" + id + "&project=" + id, "bad=x", "bad=%zz", "project=" + id + ";x=1"} {
		assertExecutionRejected(t, h, a, b, "/execution?"+query, valid, 400, log)
	}
	for _, path := range []string{"/run/control", "/engine/start", "/settings/limits", "/goal/add", "/task/retry"} {
		assertExecutionRejected(t, h, a, b, path+"?project="+id, `{}`, 403, log)
	}
	checkConsoleExecutionHTTP(t, h, valid)
	writeConsoleSourceRegistry(t, filepath.Join(a, "home"), []projectEntry{{Path: b}, {Path: filepath.Join(b, "unavailable")}})
	missingID := consoleProjectSources(a).Sources[2].ID
	assertExecutionRejected(t, h, a, b, "/execution", executionBody(missingID, "project", "start", "", 0), 500, log)
	if _, err := os.Stat(filepath.Join(b, "unavailable", ".theora")); !os.IsNotExist(err) {
		t.Fatal("unavailable source was created", err)
	}
}

func assertExecutionRejected(t *testing.T, h http.Handler, a, b, path, body string, code int, log func(string, ...any)) {
	beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
	out := projectRequest(h, "POST", path, "application/json", body)
	log("rejected %s %s -> HTTP %d %s", path, body, out.Code, out.Body.String())
	if out.Code != code || projectDBImage(t, a) != beforeA || projectDBImage(t, b) != beforeB {
		t.Fatal(path, body, out.Code, out.Body, "unexpected status or write")
	}
}

func checkConsoleExecutionHTTP(t *testing.T, h http.Handler, body string) {
	for _, tc := range []struct {
		method, host, key, value string
		code                     int
	}{
		{"POST", "evil:1234", "", "", 403}, {"POST", "localhost:1234", "Origin", "http://evil:1234", 403},
		{"POST", "localhost:1234", "Origin", "null", 403}, {"POST", "localhost:1234", "Sec-Fetch-Site", "cross-site", 403},
		{"POST", "localhost:1234", "Content-Type", "text/plain", 400}, {"GET", "localhost:1234", "", "", 405},
		{"POST", "127.0.0.1:1234", "Origin", "http://127.0.0.1:1234", 200},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+"/execution", strings.NewReader(strings.Replace(body, `"action":"start"`, `"action":"stop"`, 1)))
		r.Header.Set("Content-Type", "application/json")
		if tc.key != "" {
			r.Header.Set(tc.key, tc.value)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code {
			t.Fatal(tc, out.Code, out.Body)
		}
	}
	out := projectRequest(h, "POST", "/execution", "application/json", `{"padding":"`+strings.Repeat("x", 64*1024)+`"}`)
	if out.Code != 400 {
		t.Fatal("oversized body", out.Code)
	}
}

func TestConsoleExecutionLaunch(t *testing.T) {
	for _, mode := range []string{"scope", "concurrent", "conflict", "failed", "exited", "not-ready", "wrong-source", "unsupported", "old-parent"} {
		t.Run(mode, func(t *testing.T) { checkConsoleExecutionLaunch(t, mode) })
	}
}

func checkConsoleExecutionLaunch(t *testing.T, mode string) {
	log := consoleExecutionEvidence(t)
	a, _, b, sb, id, c, h := consoleExecutionFixture(t)
	beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
	wait := make(chan struct{})
	defer close(wait)
	calls := 0
	c.start = func(binary string, args []string, project, name string) (int, func() error, error) {
		calls++
		if binary != "fixture.exe" || !reflect.DeepEqual(args, []string{"run"}) || project != b || name != "run.log" {
			t.Error(binary, args, project, name)
		}
		if projectDBImage(t, b) != beforeB {
			t.Error("selection saved before waiting cold start")
		}
		if mode == "failed" {
			return 0, nil, errors.New("fixture launch failure")
		}
		if mode == "exited" {
			return os.Getpid(), func() error { return errors.New("fixture parent exit") }, nil
		}
		if mode != "not-ready" {
			opts := parentTestOptions("fixture.exe", io.Discard, io.Discard)
			if code, err := writeParentControl(context.Background(), b, []string{"run", "--child"}, opts); err != nil || code != 0 {
				t.Error(code, err)
			}
			selectedConsoleExecution(t, sb)
			readyConsoleExecution(t, b)
			if mode == "wrong-source" {
				writeTestFile(t, runtimePath(b, "execution.json"), fmt.Sprintf(`{"project":%q,"pid":%d,"address":"127.0.0.1:1"}`, a, os.Getpid()))
			}
			if mode == "conflict" {
				if _, err := sb.SetExecutionAutoStart(context.Background(), true, 1); err != nil {
					t.Error(err)
				}
			}
		}
		return os.Getpid(), func() error { <-wait; return nil }, nil
	}
	if mode == "unsupported" {
		c.support = func(context.Context, string) (executionSupport, error) { return executionSupport{Parent: 1}, nil }
	}
	if mode == "old-parent" {
		if err := writeParentState(b, parentState{PID: os.Getpid()}); err != nil {
			t.Fatal(err)
		}
	}
	out := requestConsoleExecutionLaunch(t, h, id, mode)
	log("mode=%s launches=%d response=HTTP %d %s", mode, calls, out.Code, out.Body.String())
	if projectDBImage(t, a) != beforeA {
		t.Fatal("target launch changed console project")
	}
	checkConsoleExecutionLaunchResult(t, mode, sb, out, calls)
	if mode == "scope" {
		runConsoleExecutionProvider(t, b, sb, log)
	}
	if mode == "conflict" {
		next := projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "task", "start", "g/a", 2))
		if next.Code != 200 || calls != 1 {
			t.Fatal("fresh request after startup conflict", next.Code, next.Body, calls)
		}
		selectedConsoleExecution(t, sb, "g/a")
		log("fresh generation after startup conflict -> HTTP %d %s; launches=%d", next.Code, next.Body.String(), calls)
	}
}

func requestConsoleExecutionLaunch(t *testing.T, h http.Handler, id, mode string) *httptest.ResponseRecorder {
	body := executionBody(id, "task", "start", "g/b", 0)
	if mode == "concurrent" {
		results := make(chan *httptest.ResponseRecorder, 2)
		for n := 0; n < 2; n++ {
			go func() { results <- projectRequest(h, "POST", "/execution", "application/json", body) }()
		}
		first, second := <-results, <-results
		if first.Code+second.Code != 609 {
			t.Fatal(first.Code, first.Body, second.Code, second.Body)
		}
		if first.Code == 200 {
			return first
		}
		return second
	}
	if mode == "not-ready" || mode == "wrong-source" {
		out := canceledExecutionRequest(h, body)
		if mode == "wrong-source" {
			body = executionBody(id, "task", "start", "g/b", 1)
		}
		second := canceledExecutionRequest(h, body)
		if second.Code != 500 {
			t.Fatal(second.Code, second.Body)
		}
		return out
	}
	return projectRequest(h, "POST", "/execution", "application/json", body)
}

func canceledExecutionRequest(h http.Handler, body string) *httptest.ResponseRecorder {
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	r := httptest.NewRequest("POST", "http://localhost:1234/execution", strings.NewReader(body)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}

func checkConsoleExecutionLaunchResult(t *testing.T, mode string, s *store.Store, out *httptest.ResponseRecorder, calls int) {
	wantCalls, wantCode := 1, 500
	switch mode {
	case "scope", "concurrent":
		wantCode = 200
	case "conflict":
		wantCode = 409
	case "old-parent", "unsupported":
		wantCalls, wantCode = 0, 503
	}
	if calls != wantCalls || out.Code != wantCode {
		t.Fatal(mode, calls, out.Code, out.Body)
	}
	value := checkConsoleExecutionResponse(t, s, out, wantCode)
	if mode == "old-parent" && !strings.Contains(fmt.Sprint(value["error"]), "restart") {
		t.Fatal(value)
	}
	control, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if mode == "conflict" && (!control.AutoStart || control.Generation != 2) {
		t.Fatal("startup overwrote another command", control)
	}
	wantGeneration := int64(0)
	if mode == "wrong-source" {
		wantGeneration = 1
	}
	if wantCode == 500 && control.Generation != wantGeneration {
		t.Fatal("failed launch saved intent", control)
	}
}

func checkConsoleExecutionResponse(t *testing.T, s *store.Store, out *httptest.ResponseRecorder, code int) map[string]any {
	var value map[string]any
	if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if value["scope"] != "task" || value["action"] != "start" || value["target"] != "g/b" {
		t.Fatal("lost intent", value)
	}
	if code == 200 {
		selectedConsoleExecution(t, s, "g/a", "g/b")
		if value["accepted"] != true || value["generation"] != float64(2) {
			t.Fatal(value)
		}
	} else {
		selectedConsoleExecution(t, s)
		if value["accepted"] != false || value["error"] == nil {
			t.Fatal("failure shown as success", value)
		}
	}
	return value
}

func checkTaskExecutionBefore(t *testing.T, s *store.Store) {
	ctx := context.Background()
	tasks := []graph.Task{{GoalID: "path", ID: "c", Status: graph.Pending}, {GoalID: "path", ID: "end", Status: graph.Pending}, {GoalID: "path", ID: "done", Status: graph.ReadyStatus}}
	edges := []graph.Edge{{GoalID: "path", FromGoal: "g", From: "b", To: "c"}, {GoalID: "path", From: "c", To: "end"}, {GoalID: "path", From: "done", To: "end"}}
	if err := s.AddGoal(ctx, graph.Goal{ID: "path"}, tasks, edges); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, graph.TaskRef{GoalID: "path", ID: "done"}, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, graph.TaskRef{GoalID: "path", ID: "done"}, graph.Event{Kind: graph.AttemptMerged, Commit: "fixture"})
	task, err := consoleTask(ctx, s, "path/end")
	if err != nil {
		t.Fatal(err)
	}
	rows := task["execution_before"].([]consoleRow)
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row["goal"].(string)+"/"+row["id"].(string)] = true
	}
	if len(rows) != 3 || !seen["path/c"] || !seen["g/a"] || !seen["g/b"] {
		t.Fatal("incomplete unfinished prerequisite scope", rows)
	}
}

func TestConsoleTaskExecution(t *testing.T) { runConsoleControls(t, "task") }

func TestConsoleBulkExecution(t *testing.T) { runConsoleControls(t, "bulk") }

func TestConsoleExecutionReads(t *testing.T) { runConsoleControls(t, "reads") }

func runConsoleControls(t *testing.T, mode string) {
	log := consoleExecutionEvidence(t)
	hub := &changeHub{}
	store.SetCommitNotifier(hub.commit)
	defer store.SetCommitNotifier(nil)
	a, sa, b, sb, id, control, _ := consoleExecutionFixture(t)
	readyConsoleExecution(t, a)
	readyConsoleExecution(t, b)
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go port.serve(func() {})
	defer port.close()
	remove, err := publishExecutionEndpoint(b, port)
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	for _, s := range []*store.Store{sa, sb} {
		var tasks []graph.Task
		for _, name := range []string{"pauseoff", "pauseon", "readyon", "pendingon", "stopping", "active", "blocked"} {
			tasks = append(tasks, graph.Task{GoalID: "matrix", ID: name, Title: name, Spec: "fixture", Touches: []string{name}, Status: graph.ReadyStatus})
		}
		if err := s.AddGoal(context.Background(), graph.Goal{ID: "matrix", Title: "State matrix"}, tasks, nil); err != nil {
			t.Fatal(err)
		}
	}
	checkTaskExecutionBefore(t, sb)
	reset := func() {
		for _, project := range []string{a, b} {
			projectionSQL(t, project, `UPDATE run_control SET execution_contract=1,auto_start=0; UPDATE tasks SET execution_selected=0;
    UPDATE tasks SET status='paused' WHERE id IN ('pauseoff','pauseon');
    UPDATE tasks SET status='pending' WHERE id='pendingon';
    UPDATE tasks SET status='running' WHERE id IN ('stopping','active');
    UPDATE tasks SET status='blocked',blocked_reason='needs_input: fixture' WHERE id='blocked';
    UPDATE tasks SET execution_selected=1 WHERE id IN ('pauseon','readyon','pendingon','active')`)
		}
	}
	closeHub, err := startChangeHub(context.WithValue(t.Context(), changeHubKey{}, hub), a, control.signals)
	if err != nil {
		t.Fatal(err)
	}
	defer closeHub()
	server := httptest.NewUnstartedServer(nil)
	handler := uiHandlerControl(sa, a, server.Listener.Addr().String(), control.wake, control.signals, control)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fixture/reset":
			reset()
			control.signals.change(a, []string{"tasks", "run_control"})
			control.signals.change(b, []string{"tasks", "run_control"})
			w.WriteHeader(204)
		case "/fixture/zero":
			projectionSQL(t, b, `UPDATE run_control SET execution_contract=0`)
			control.signals.change(b, []string{"run_control"})
			w.WriteHeader(204)
		case "/fixture/finish":
			query := `UPDATE tasks SET status='paused' WHERE goal_id='matrix' AND id='active'`
			if mode == "bulk" {
				query = `UPDATE tasks SET status='paused' WHERE status='running'`
			}
			projectionSQL(t, b, query)
			control.signals.change(b, []string{"tasks"})
			w.WriteHeader(204)
		default:
			handler.ServeHTTP(w, r)
		}
	})
	server.Start()
	defer server.Close()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "console_execution_test.mjs", server.URL, filepath.Join(b, "browser"), id, mode)
	output, err := cmd.CombinedOutput()
	log("command=%v\n%s", cmd.Args, output)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "reads" {
		return
	}
	// The browser selected g/a in B, never A. Bulk mode leaves the whole
	// Goal selected so the provider check also exercises its dependent wait.
	selected := projectionRows(t, sb)["g/a"]["execution"].(consoleRow)["selected"]
	if selected != true || projectionRows(t, sa)["g/a"]["execution"].(consoleRow)["selected"] != false {
		t.Fatal("Task source or prerequisite selection lost")
	}
	if mode == "bulk" {
		if projectionRows(t, sb)["g/b"]["execution"].(consoleRow)["selected"] != true {
			t.Fatal("bulk Goal start lost dependent selection")
		}
	} else {
		projectionSQL(t, b, `UPDATE tasks SET execution_selected=0 WHERE goal_id!='g' OR id!='a'; UPDATE tasks SET status='paused' WHERE status='running'`)
	}
	runConsoleExecutionProvider(t, b, sb, log)
}

func runConsoleExecutionProvider(t *testing.T, project string, s *store.Store, log func(string, ...any)) {
	gitTest(t, project, "init", "-b", "main")
	gitTest(t, project, "config", "user.name", "Test")
	gitTest(t, project, "config", "user.email", "test@local")
	writeTestFile(t, filepath.Join(project, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(project, "theora.gate.json"), `{"commands":[["go","version"]]}`)
	gitTest(t, project, "add", ".gitignore", "theora.gate.json")
	gitTest(t, project, "commit", "-m", "API fixture")
	repo, err := gitops.Open(context.Background(), project, "main")
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan codex.Request, 4)
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		requests <- req
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	cfg := config.Default(project, config.DefaultRoles(project))
	role := engine.Role{Provider: "codex", Model: "fake-api", ContextTokens: 166667}
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{},
		Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role},
		ProjectPath: project, Branch: "main", RoleContractsDir: cfg.Project.RoleContracts,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }}
	cancel, done := startComparisonChild(t, deps)
	awaitComparisonRequest(t, requests, done)
	for _, key := range []string{"g/b", "other/a", "theora-compare-test/arm"} {
		ref, err := taskReference(key)
		if err != nil {
			t.Fatal(err)
		}
		runs, err := s.Runs(context.Background(), ref, nil)
		if err != nil || len(runs) != 0 {
			t.Fatal("unselected or dependent task reached provider", key, runs, err)
		}
	}
	first, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil || first.Status != graph.Running || first.Attempt != 1 {
		t.Fatal(first, err)
	}
	stopComparisonChild(t, cancel, done)
	log("real temporary Git + fake provider: API-selected prerequisite g/a entered attempt 1; g/b waited; unrelated Goal/comparison had no runs")
}
