package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseConsoleExecutionScope(t *testing.T) {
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

func consoleExecutionEvidence(t *testing.T) func(string, ...any) { return t.Logf }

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

func executionBody(id, scope, action, target string, generation int64) string {
	data, _ := json.Marshal(map[string]any{"project": id, "scope": scope, "action": action, "target": target, "expected_generation": generation})
	return string(data)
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
