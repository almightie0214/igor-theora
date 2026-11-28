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
	"time"
)

func caseConsoleExecutionScope(t *testing.T) {
	t.Run("project-startup", caseConsoleExecutionProjectStartup)
	t.Run("batch", caseConsoleExecutionBatch)
	testHome(t)
	log := consoleExecutionEvidence(t)
	a, sa, b, sb, id, _, h := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, b)
	checkConsoleGoalExecution(t, h, id)
	checkConsoleOwnership(t, h, a, b, id)
	beforeA := projectDBImage(t, a)
	for _, tc := range []struct {
		scope, action, target, extra string
		generation                   int64
		keys                         []string
	}{
		{"task", "start", "G-1/T-2", "", 0, []string{"G-1/T-1", "G-1/T-2"}},
		{"task", "stop", "G-1/T-2", "", 1, []string{"G-1/T-1"}},
		{"project", "auto", "", `,"enabled":true`, 2, []string{"G-1/T-1"}},
		{"project", "stop", "", "", 3, nil},
		{"project", "start", "", "", 4, []string{"G-1/T-1", "G-1/T-2", "G-2/T-5"}},
		{"goal", "stop", "G-1", "", 5, []string{"G-2/T-5"}},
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
	out := projectRequest(h, "POST", "/execution", "application/json", executionBody(currentID, "task", "start", "G-1/T-1", 0))
	var response consoleRow
	if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil || out.Code != 200 || response["accepted"] != true || response["snapshot"] != nil || response["generation"] == nil || response["control"] == nil {
		t.Fatal(out.Code, out.Body, err)
	}
	selectedConsoleExecution(t, sa, "G-1/T-1")
	selectedConsoleExecution(t, sb, "G-2/T-5")
	checkConsoleRestart(t, h, a, b, id, sb, wake)
	log("registered source isolation; strict invalid/terminal/foreign/comparison refusal; Host/Origin: verified")
}

func caseConsoleExecutionBatch(t *testing.T) {
	testHome(t)
	a, _, b, sb, id, _, h := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, b)
	if _, err := sb.SetExecutionAutoStart(context.Background(), true, 0); err != nil {
		t.Fatal(err)
	}
	beforeA := projectDBImage(t, a)
	for i, tc := range []struct {
		action            string
		targets, selected []string
	}{
		{"start", []string{"G-1/T-2"}, []string{"G-1/T-1", "G-1/T-2"}},
		{"start", []string{"G-2/T-5"}, []string{"G-1/T-1", "G-1/T-2", "G-2/T-5"}},
		{"stop", []string{"G-1/T-1", "G-1/T-2"}, []string{"G-2/T-5"}},
	} {
		checkConsoleBatchApply(t, h, sb, id, tc.action, int64(i+1), tc.targets, tc.selected)
		awaitSignal(t, wake)
		if projectDBImage(t, a) != beforeA {
			t.Fatal("batch changed unrelated project")
		}
	}
	checkConsoleBatchRejections(t, h, a, b, id)
	checkConsoleBatchWake(t, h, sb, a, b, id)
}

func checkConsoleBatchApply(t *testing.T, h http.Handler, s *store.Store, id, action string, generation int64, targets, selected []string) {
	out := consoleProjectPost(h, "/execution?project="+id, executionTasksBody(id, action, generation, targets...))
	var value consoleRow
	if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if out.Code != 200 || value["accepted"] != true || value["generation"] != float64(generation+1) || value["target"] != nil || value["snapshot"] != nil {
		t.Fatal(out.Code, value)
	}
	list, _ := value["targets"].([]any)
	if fmt.Sprint(list) != fmt.Sprint(targets) {
		t.Fatal("batch intent missing from response", value)
	}
	selectedConsoleExecution(t, s, selected...)
	control, err := s.ExecutionControl(context.Background())
	if err != nil || control.Generation != generation+1 || !control.AutoStart {
		t.Fatal(control, err, "batch changed auto selection")
	}
	for _, key := range targets {
		goal, task, _ := strings.Cut(key, "/")
		state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: goal, ID: task})
		if err != nil || state.Generation != generation+1 {
			t.Fatal(key, state, err)
		}
	}
}

func checkConsoleBatchWake(t *testing.T, h http.Handler, s *store.Store, a, b, id string) {
	beforeA := projectDBImage(t, a)
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := port.listener.Addr().String()
	if err := port.listener.Close(); err != nil {
		t.Fatal(err)
	}
	designOK(t, readyConsoleExecutionAt(b, address))
	out := consoleProjectPost(h, "/execution", executionTasksBody(id, "stop", 4, "G-2/T-5", "G-1/T-1"))
	var value consoleRow
	if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if out.Code != 500 || value["accepted"] != true || value["generation"] != float64(5) || value["error"] == nil || value["control"] == nil || value["snapshot"] != nil {
		t.Fatal("wake failure lost accepted batch", out.Code, value)
	}
	selectedConsoleExecution(t, s)
	if projectDBImage(t, a) != beforeA {
		t.Fatal("wake failure changed other project")
	}
}

func checkConsoleBatchRejections(t *testing.T, h http.Handler, a, b, id string) {
	valid := executionTasksBody(id, "stop", 4, "G-2/T-5", "G-1/T-1")
	for _, tc := range []struct {
		target string
		code   int
	}{
		{"G-99/T-99", 400}, {"G-5/T-8", 400}, {"G-1/T-3", 409}, {"G-3/T-6", 409},
		{"G-4/T-7", 400}, {store.DesignGoal + "/" + store.DesignTask, 400},
		{"G-1", 400}, {"G-1/T-1/extra", 400}, {"", 400}, {"G-2/T-5", 400},
	} {
		body := executionTasksBody(id, "stop", 4, "G-2/T-5", tc.target)
		assertExecutionRejected(t, h, a, b, "/execution", body, tc.code, t.Logf)
	}
	for _, body := range []string{
		executionTasksBody(id, "restart", 4, "G-1/T-1"), executionTasksBody(id, "auto", 4, "G-1/T-1"),
		executionTasksBody(id, "stop", 4), executionTasksBody(id, "stop", 4, []string{}...),
		strings.Replace(valid, `"targets":["G-2/T-5","G-1/T-1"]`, `"targets":["G-2/T-5",null]`, 1),
		strings.Replace(valid, `"targets":["G-2/T-5","G-1/T-1"]`, `"targets":"G-2/T-5"`, 1),
		strings.TrimSuffix(valid, "}") + `,"target":""}`, strings.TrimSuffix(valid, "}") + `,"enabled":false}`,
		strings.TrimSuffix(valid, "}") + `,"targets":["G-1/T-1"]}`, strings.TrimSuffix(valid, "}") + `,"TargetS":[]}`,
		strings.Replace(valid, `"scope":"tasks"`, `"scope":"task"`, 1),
		strings.Replace(valid, `"scope":"tasks"`, `"scope":"project"`, 1),
		strings.Replace(valid, `"targets":["G-2/T-5","G-1/T-1"]`, `"target":"G-1/T-1","targets":[]`, 1),
		strings.Replace(valid, `,"targets":["G-2/T-5","G-1/T-1"]`, ``, 1),
		strings.TrimSuffix(executionBody(id, "task", "start", "G-1/T-1", 4), "}") + `,"targets":[]}`,
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":null`, 1),
		strings.Replace(valid, `"targets":["G-2/T-5","G-1/T-1"]`, `"targets":["`+strings.Repeat("x", 64*1024)+`"]`, 1),
	} {
		assertExecutionRejected(t, h, a, b, "/execution", body, 400, t.Logf)
	}
	assertExecutionRejected(t, h, a, b, "/execution", executionTasksBody(id, "stop", 3, "G-2/T-5", "G-1/T-1"), 409, t.Logf)
	currentID := consoleProjectSources(a).Sources[0].ID
	assertExecutionRejected(t, h, a, b, "/execution?project="+currentID, valid, 400, t.Logf)
}

func checkConsoleGoalExecution(t *testing.T, h http.Handler, id string) {
	out := projectRequest(h, "GET", "/api/goal/G-1?project="+id, "", "")
	var detail struct {
		Execution map[string]any   `json:"execution"`
		Tasks     []map[string]any `json:"tasks"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &detail) != nil || len(detail.Tasks) != 4 {
		t.Fatal(out.Code, out.Body)
	}
	if detail.Execution["available"] != true {
		t.Fatal(detail.Execution)
	}
	if _, exists := detail.Execution["contract"]; exists {
		t.Fatal(detail.Execution)
	}
	for _, task := range detail.Tasks {
		control, ok := task["execution_control"].(map[string]any)
		if task["execution"] == nil || !ok || control["available"] != true {
			t.Fatal(task)
		}
		if _, exists := control["contract"]; exists {
			t.Fatal(control)
		}
	}
}

func checkConsoleRestart(t *testing.T, h http.Handler, a, b, id string, s *store.Store, wake <-chan struct{}) {
	beforeA := projectDBImage(t, a)
	control, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	consoleTransition(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	for _, tc := range []struct {
		scope, target string
		code          int
	}{{"goal", "G-1", 400}, {"task", "G-1/T-1", 200}} {
		beforeB := projectDBImage(t, b)
		out := projectRequest(h, "POST", "/execution?project="+id, "application/json", executionBody(id, tc.scope, "restart", tc.target, control.Generation))
		t.Logf("%s restart -> HTTP %d %s", tc.scope, out.Code, out.Body.String())
		if out.Code != tc.code || projectDBImage(t, a) != beforeA {
			t.Fatal(tc, out.Code, out.Body)
		}
		if tc.code == 400 {
			if projectDBImage(t, b) != beforeB {
				t.Fatal("rejected restart changed target database")
			}
			continue
		}
		if !strings.Contains(out.Body.String(), `"accepted":true`) {
			t.Fatal(out.Body)
		}
		awaitSignal(t, wake)
		selectedConsoleExecution(t, s, "G-1/T-1", "G-2/T-5")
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

func checkConsoleExecutionRejections(t *testing.T, h http.Handler, a, b, id string, log func(string, ...any)) {
	valid := executionBody(id, "task", "start", "G-1/T-1", 6)
	for _, tc := range []struct {
		scope, action, target string
		want                  int
	}{
		{"bad", "start", "G-1/T-1", 400}, {"task", "bad", "G-1/T-1", 400}, {"task", "auto", "G-1/T-1", 400},
		{"goal", "start", "G-1/T-1", 400}, {"project", "start", "G-1", 400}, {"task", "stop", "G-99/T-99", 400}, {"task", "start", "G-5/T-8", 400},
		{"task", "start", "G-1/T-3", 409}, {"goal", "start", "G-3", 409},
		{"task", "start", "G-4/T-7", 400}, {"task", "stop", store.DesignGoal + "/" + store.DesignTask, 400},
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
		strings.Replace(valid, `"project"`, `"Project"`, 1), strings.Replace(valid, `"target":"G-1/T-1"`, `"target":null`, 1),
		valid + ` {}`, strings.TrimSuffix(valid, "}") + `,"enabled":false}`, strings.TrimSuffix(valid, "}") + `,"enabled":null}`,
	} {
		assertExecutionRejected(t, h, a, b, "/execution", body, 400, log)
	}
	assertExecutionRejected(t, h, a, b, "/execution", executionBody(id, "task", "start", "G-1/T-1", 0), 409, log)
	for _, query := range []string{"project=", "project=unknown", "project=" + id + "&project=" + id, "bad=x", "bad=%zz", "project=" + id + ";x=1"} {
		assertExecutionRejected(t, h, a, b, "/execution?"+query, valid, 400, log)
	}
	// Only paths that change one project's database or engine accept a source.
	for path, code := range map[string]int{
		"/run/control": 405, "/engine/start": 400,
		"/settings/limits": 400, "/goal/add": 400, "/task/tell": 400,
	} {
		assertExecutionRejected(t, h, a, b, path+"?project="+id, `{}`, code, log)
	}
	checkConsoleExecutionHTTP(t, h, valid)
	writeConsoleSourceRegistry(t, filepath.Join(a, "home"), []projectEntry{{Path: b}, {Path: filepath.Join(b, "unavailable")}})
	missingID := consoleProjectSources(a).Sources[2].ID
	assertExecutionRejected(t, h, a, b, "/execution", executionBody(missingID, "project", "start", "", 0), 500, log)
	if _, err := os.Stat(filepath.Join(b, "unavailable", ".theora")); !os.IsNotExist(err) {
		t.Fatal("unavailable source was created", err)
	}
}

func checkConsoleOwnership(t *testing.T, h http.Handler, a, b, id string) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".theora", "data", "run.state")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"unavailable", "leaving", "absent"} {
		projects := []hostProjectState{{Name: "target", Path: b, Status: status, Reason: "blocked member"}}
		if status == "absent" {
			projects = []hostProjectState{}
		}
		data, err := json.Marshal(map[string]any{"writer_pid": os.Getpid(), "projects": projects})
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, path, string(data))
		assertExecutionRejected(t, h, a, b, "/execution", executionBody(id, "project", "start", "", 0), 503, t.Logf)
	}
	writeTestFile(t, path, string(original))
}

func caseConsoleExecutionProjectStartup(t *testing.T) {
	for _, mode := range []string{"unavailable", "pending", "ready"} {
		t.Run(mode, func(t *testing.T) {
			testHome(t)
			a, sa, b, sb, id, c, h := consoleExecutionFixture(t)
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			for generation := int64(0); generation < 5; generation++ {
				if _, err := sb.SetExecutionAutoStart(ctx, true, generation); err != nil {
					t.Fatal(err)
				}
			}
			wait := make(chan struct{})
			defer func() {
				close(wait)
				if c.execution != nil {
					awaitSignal(t, c.execution.done)
				}
			}()
			launches := 0
			c.start = func(string, []string, string, string) (int, func() error, error) {
				launches++
				for _, project := range []string{a, b} {
					if code, err := writeChildControl(ctx, project, arguments{}); code != 0 || err != nil {
						t.Fatal(code, err)
					}
				}
				if mode == "pending" {
					cancel()
				} else {
					readyConsoleExecution(t, b)
					if mode == "unavailable" {
						root, err := engineRoot()
						if err != nil {
							t.Fatal(err)
						}
						data, err := json.Marshal(map[string]any{"writer_pid": os.Getpid(), "projects": []hostProjectState{{Path: b, Status: "running"}, {Path: a, Status: "unavailable", Reason: "project admission failed"}}})
						if err != nil {
							t.Fatal(err)
						}
						writeTestFile(t, filepath.Join(root, ".theora", "data", "run.state"), string(data))
					}
				}
				return os.Getpid(), func() error { <-wait; return nil }, nil
			}
			currentID := consoleProjectSources(a).Sources[0].ID
			r := httptest.NewRequest("POST", "http://127.0.0.1:1234/execution", strings.NewReader(executionBody(currentID, "task", "start", "G-1/T-1", 0))).WithContext(ctx)
			r.Header.Set("Content-Type", "application/json")
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			want := map[string]int{"unavailable": 503, "pending": 500, "ready": 200}[mode]
			if out.Code != want {
				t.Fatal(out.Code, out.Body)
			}
			if mode == "pending" {
				readyConsoleExecution(t, b)
			}
			beforeA := projectDBImage(t, a)
			out = consoleProjectPost(h, "/execution", executionTasksBody(id, "start", 6, "G-1/T-1", "G-1/T-2"))
			if out.Code != 200 || !strings.Contains(out.Body.String(), `"accepted":true`) || !strings.Contains(out.Body.String(), `"generation":7`) {
				t.Fatal("second project inherited first project's startup generation", out.Code, out.Body)
			}
			selectedConsoleExecution(t, sb, "G-1/T-1", "G-1/T-2")
			if launches != 1 || projectDBImage(t, a) != beforeA {
				t.Fatal("shared startup relaunched or changed first project", launches)
			}
			assertExecutionRejected(t, h, a, b, "/execution", executionTasksBody(id, "start", 6, "G-1/T-1", "G-1/T-2"), 409, t.Logf)
			if mode != "ready" {
				selectedConsoleExecution(t, sa)
			}
		})
	}
}

func consoleExecutionEvidence(t *testing.T) func(string, ...any) { return t.Logf }

func caseConsoleExecutionWriteScope(t *testing.T) {
	testHome(t)
	log := consoleExecutionEvidence(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a}, {Path: b}})
	seedConsoleExecution(t, b, sb)
	wakeB := readyConsoleExecution(t, b)
	wakeA := wakeB
	// No injected endpoint: every wake resolves from the project it names.
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), a, "", signals)
	h := uiHandlerControl(sa, a, "127.0.0.1:1234", "", signals, c)
	ctx := context.Background()
	id := consoleProjectSources(a).Sources[1].ID
	if _, _, err := sb.RegisterGoal(ctx, graph.Goal{Title: "w", Spec: "s"}, []graph.Task{{Title: "w", Spec: "s", Touches: []string{"w.txt"}, Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	consoleTransition(t, sb, graph.TaskRef{GoalID: "G-5", ID: "T-8"}, graph.Event{Kind: graph.AttemptStarted})
	compareSQL(t, compareDB(t, b), `UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?`, string(graph.GateFailed), "G-5", "T-8")
	beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
	for _, tc := range []struct {
		path, media, body string
	}{{"/task/tell", "application/x-www-form-urlencoded", "task=G-5/T-8&text=continue"},
		{"/goal/add", "application/json", `{"title":"Added","spec":"s","tasks":[{"title":"One","spec":"s","touches":["x.txt"]}]}`},
		{"/goal/close", "application/x-www-form-urlencoded", "goal=G-2&reason=withdrawn"},
	} {
		out := projectRequest(h, "POST", tc.path+"?project="+id, tc.media, tc.body)
		log("%s?project=%s -> HTTP %d %s", tc.path, id, out.Code, out.Body.String())
		if out.Code != 200 {
			t.Fatal(tc.path, out.Code, out.Body)
		}
		awaitSignal(t, wakeB)
		if projectDBImage(t, a) != beforeA {
			t.Fatal(tc.path, "changed the console project")
		}
	}
	if projectDBImage(t, b) == beforeB {
		t.Fatal("requested project unchanged")
	}
	checkConsoleHomeWrites(t, h, a, wakeA, wakeB)
	consoleGoalWake(t, h, sb, a, b, id, wakeA, wakeB)
	log("requested project only; console project unchanged; unknown source 400; goal add: verified")
}

func checkConsoleHomeWrites(t *testing.T, h http.Handler, a string, wakeA, wakeB <-chan struct{}) {
	for i, query := range []string{"", "?project=" + consoleProjectSources(a).Sources[0].ID} {
		before := projectDBImage(t, a)
		body := fmt.Sprintf(`{"title":"Home %d","spec":"s","tasks":[{"title":"One","spec":"s","touches":["x.txt"]}]}`, i)
		out := consoleProjectPost(h, "/goal/add"+query, body)
		if out.Code != 200 || projectDBImage(t, a) == before {
			t.Fatal(query, out.Code, out.Body)
		}
		awaitSignal(t, wakeA)
	}
	before := projectDBImage(t, a)
	if out := consoleProjectPost(h, "/goal/add?project="+strings.Repeat("0", 64), `{}`); out.Code != 400 || projectDBImage(t, a) != before {
		t.Fatal("unknown source", out.Code, out.Body)
	}
}

func consoleGoalWake(t *testing.T, h http.Handler, sb *store.Store, a, b, id string, wakeA, wakeB <-chan struct{}) {
	before := projectDBImage(t, b)
	body := `{"title":"Wake","spec":"s","tasks":[{"title":"One","spec":"s","touches":["x.txt"]}]}`
	out := projectRequest(h, "POST", "/goal/add?project="+id, "application/json", body)
	if out.Code != 200 || projectDBImage(t, b) == before {
		t.Fatal("goal add", out.Code, out.Body)
	}
	var added struct{ Goal string }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &added))
	if goals, err := sb.Goals(context.Background()); err != nil || !consoleHasGoal(goals, added.Goal) {
		t.Fatal(goals, err)
	}
	awaitSignal(t, wakeB)
	checkConsolePendingWake(t, h, a, b, id, body)
	select {
	case <-wakeA:
		t.Fatal("goal add woke the console project")
	default:
	}
}

func checkConsolePendingWake(t *testing.T, h http.Handler, a, b, id, body string) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	path := runtimePath(root, "execution.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"missing", "invalid"} {
		if state == "invalid" {
			writeTestFile(t, path, "invalid")
		}
		if address, err := ownedWakeAddress(b, ""); err == nil || address != "" {
			t.Fatal(state, address, err)
		}
		beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
		input := strings.Replace(body, `"title":"Wake"`, `"title":"`+state+`"`, 1)
		out := projectRequest(h, "POST", "/goal/add?project="+id, "application/json", input)
		if out.Code != 200 || projectDBImage(t, a) != beforeA || projectDBImage(t, b) == beforeB {
			t.Fatal(state, out.Code, out.Body)
		}
	}
}

func consoleProjectPost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	return projectRequest(h, "POST", path, "application/json", body)
}

func consoleTransition(t *testing.T, s *store.Store, ref graph.TaskRef, ev graph.Event) {
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(context.Background(), ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func consoleHasGoal(goals []graph.Goal, id string) bool {
	for _, goal := range goals {
		if goal.ID == id {
			return true
		}
	}
	return false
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
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a}, {Path: b}})
	seedConsoleExecution(t, a, sa)
	seedConsoleExecution(t, b, sb)
	if _, _, err := sa.RegisterGoal(context.Background(), graph.Goal{Title: "foreign", Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Touches: []string{"f.txt"}, Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	id := consoleProjectSources(a).Sources[1].ID
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), a, "127.0.0.1:1", signals)
	c.binary = "fixture.exe"
	c.start = func(string, []string, string, string) (int, func() error, error) {
		return 0, nil, errors.New("unexpected launch")
	}
	return a, sa, b, sb, id, c, uiHandlerControl(sa, a, "127.0.0.1:1234", "127.0.0.1:1", signals, c)
}

func executionTasksBody(id, action string, generation int64, targets ...string) string {
	data, _ := json.Marshal(map[string]any{"project": id, "scope": "tasks", "action": action, "targets": targets, "expected_generation": generation})
	return string(data)
}

func executionBody(id, scope, action, target string, generation int64) string {
	data, _ := json.Marshal(map[string]any{"project": id, "scope": scope, "action": action, "target": target, "expected_generation": generation})
	return string(data)
}

func readyConsoleExecution(t *testing.T, project string) <-chan struct{} {
	address, accepted := quotaListener(t)
	designOK(t, readyConsoleExecutionAt(project, address))
	return accepted
}

func readyConsoleExecutionAt(project, address string) error {
	root, err := engineRoot()
	if err != nil {
		return err
	}
	if err := writeParentState(parentState{PID: os.Getpid()}); err != nil {
		return err
	}
	projects := []hostProjectState{}
	for _, source := range consoleProjectSources(project).Sources {
		projects = append(projects, hostProjectState{Name: source.Name, Path: source.Path, Status: "running"})
	}
	data, err := json.Marshal(map[string]any{"writer_pid": os.Getpid(), "projects": projects})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, ".theora", "data", "run.state"), data, 0600); err != nil {
		return err
	}
	data, err = json.Marshal(executionEndpoint{PID: os.Getpid(), Address: address})
	if err != nil {
		return err
	}
	path := runtimePath(root, "execution.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func seedConsoleExecution(t *testing.T, project string, s *store.Store) {
	ctx := context.Background()
	tasks := []graph.Task{{ID: "1", Title: "first", Spec: "write a", Touches: []string{"a.txt"}, Status: graph.ReadyStatus},
		{ID: "2", Title: "second", Spec: "write b", Touches: []string{"b.txt"}, Status: graph.Pending},
		{ID: "3", Title: "done", Spec: "done", Touches: []string{"d.txt"}, Status: graph.ReadyStatus}}
	if _, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "g", Spec: "s"}, tasks, []graph.Edge{{From: "1", To: "2"}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE tasks SET status='done',merged_commit='fixture' WHERE goal_id='G-1' AND id='T-3'`)
	if err = errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "other", Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Touches: []string{"o.txt"}, Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "closed", Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Touches: []string{"c.txt"}, Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "G-3", "withdrawn", "human"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "compare-test", Spec: "s", Compare: true}, []graph.Task{{Title: "arm", Spec: "s", Touches: []string{"arm.txt"}, Compare: `{"pair":1}`, Status: graph.ReadyStatus}}, nil); err != nil {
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
