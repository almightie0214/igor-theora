package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleEngineMenuJS(t *testing.T) {
	testHome(t)
	dir := consoleModuleDir(t, "console_engine_menu_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_engine_menu_test.mjs")
}

func caseConsoleEngineMenuRestart(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"missing", "invalid", "next", "self-error"} {
		t.Run(mode, func(t *testing.T) {
			dir, _, c, h := writeConsole(t)
			c.binary = "self.exe"
			if mode == "self-error" {
				c.binaryError = errors.New("self executable error")
			}
			want := "self.exe"
			if mode == "invalid" {
				writeTestFile(t, runtimePath(dir, "next"), filepath.Join(dir, "outside.exe"))
			}
			if mode == "next" {
				other := runtimePath(dir, "next.exe")
				writeTestFile(t, other, "binary")
				writeTestFile(t, runtimePath(dir, "next"), other)
			}
			out := consolePost(h, "/ui/restart", `{}`)
			if mode == "self-error" {
				if out.Code != 500 || len(c.exit) != 0 {
					t.Fatal(out.Code, out.Body)
				}
				return
			}
			if out.Code != 200 {
				t.Fatal(out.Code, out.Body)
			}
			select {
			case got := <-c.exit:
				if got != want {
					t.Fatal(got, want)
				}
			default:
				t.Fatal("missing UI restart request")
			}
		})
	}
}

func caseConsoleEngineMenuStart(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"cold", "fresh", "concurrent", "alive", "failed", "without-store"} {
		t.Run(mode, func(t *testing.T) { consoleMenuStart(t, mode) })
	}
}

func consoleMenuRequest(t *testing.T, h http.Handler, path, mode string) {
	if mode == "concurrent" {
		results := make(chan *httptest.ResponseRecorder, 2)
		for i := 0; i < 2; i++ {
			go func() { results <- consolePost(h, path, `{}`) }()
		}
		a, b := <-results, <-results
		if !((a.Code == 200 && b.Code == 409) || (a.Code == 409 && b.Code == 200)) {
			t.Fatal(a.Code, a.Body, b.Code, b.Body)
		}
		return
	}
	out := consolePost(h, path, `{}`)
	want := 200
	if mode == "alive" {
		want = 409
	} else if mode == "failed" {
		want = 500
	}
	if out.Code != want {
		t.Fatal(mode, out.Code, out.Body)
	}
	if mode == "failed" && !strings.Contains(out.Body.String(), "injected launch failure") {
		t.Fatal(out.Body)
	}
}

func consoleMenuStart(t *testing.T, mode string) {
	a, sa, dir, s, _, c, h := consoleExecutionFixture(t)
	if mode == "without-store" {
		h = uiHandlerControl(nil, a, "127.0.0.1:1234", "", c.signals, c)
	}
	if mode == "fresh" {
		projectionSQL(t, dir, "DELETE FROM run_control")
	} else if _, err := s.SetExecutionAutoStart(context.Background(), true, 0); err != nil {
		t.Fatal(err)
	}
	calls := 0
	wait := make(chan struct{})
	defer close(wait)
	c.binary = "fixture.exe"
	c.support = func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}
	c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
		calls++
		if binary != "fixture.exe" || !reflect.DeepEqual(args, []string{"run"}) || project != func() string { root, _ := engineRoot(); return root }() || log != "run.log" {
			t.Error(binary, args, project, log)
		}
		if mode == "failed" {
			return 0, nil, errors.New("injected launch failure")
		}

		if code, err := writeChildControl(context.Background(), a, arguments{}); code != 0 || err != nil {
			t.Error(code, err)
		}
		if code, err := writeChildControl(context.Background(), dir, arguments{}); code != 0 || err != nil {
			t.Error(code, err)
		}
		readyConsoleExecution(t, dir)
		return os.Getpid(), func() error { <-wait; return nil }, nil
	}
	if mode == "alive" {
		readyConsoleExecution(t, dir)
	}
	consoleMenuRequest(t, h, "/engine/start", mode)
	wantCalls := 1
	if mode == "alive" {
		wantCalls = 0
	}
	if calls != wantCalls {
		t.Fatal("launches", calls, wantCalls)
	}
	control, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if mode == "cold" || mode == "concurrent" || mode == "fresh" {
		want := int64(2)
		if mode == "fresh" {
			want = 1
		}
		if control.Contract != 1 || control.AutoStart || control.Generation != want {
			t.Fatal("cold start did not reset execution", control)
		}
		selectedConsoleExecution(t, s)
		selectedConsoleExecution(t, sa)
	}
	t.Logf("%s: launches=%d; contract=%d generation=%d auto=%t", mode, calls, control.Contract, control.Generation, control.AutoStart)
}

func caseConsoleEngineSignals(t *testing.T) {
	testHome(t)
	a, _, b, _, id, c, h := consoleExecutionFixture(t)
	readyConsoleExecution(t, b)
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	woke := ""
	c.wakeEngine = func(project, address string) {
		woke = project
		if address != "" {
			t.Error(address)
		}
	}
	out := consolePost(h, "/engine/stop", "{}")
	if out.Code != 200 || woke != root {
		t.Fatal(out.Code, out.Body, woke)
	}
	if _, err := os.Stat(runtimePath(root, "stop")); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{a, b} {
		if _, err := os.Stat(runtimePath(project, "stop")); !os.IsNotExist(err) {
			t.Fatal("project signal written", err)
		}
	}
	out = consolePost(h, "/engine/stop?project="+id, "{}")
	if out.Code != 400 {
		t.Fatal("project engine target accepted", out.Code, out.Body)
	}

}

func caseConsoleEngineObservation(t *testing.T) {
	t.Run("source-project", caseConsoleHostSource)
	testHome(t)
	a, sa, b, _, id, _, _ := consoleExecutionFixture(t)
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	state := `{"projects":[{"name":"unopened","path":"missing","status":"unavailable","reason":"not a repository"},{"name":"departing","path":"removed","status":"leaving","reason":"worker pending"}],"parent_restart_required":true}`
	writeTestFile(t, filepath.Join(root, ".theora", "data", "run.state"), state)
	var before, after consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &before)
	projects, ok := before.Engines[id]["projects"].([]any)
	if !ok || len(projects) != 2 || projects[0].(map[string]any)["reason"] != "not a repository" || before.Engines[id]["parent_restart_required"] != true {
		t.Fatal(before.Engines[id])
	}
	writeTestFile(t, filepath.Join(b, ".theora", "data", "run.state"), "invalid")
	for _, path := range []string{"/api/project-board", "/api/projects"} {
		decodeProjectJSON(t, consoleGet(t, sa, a, path), &after)
		if after.Partial || after.Engines[id]["error"] == nil || after.Engines[id]["state"] != nil {
			t.Fatal("engine observation must retain its error without hiding readable project data", after.Partial, after.Engines[id])
		}
		for _, project := range after.Projects {
			if project.Error != "" {
				t.Fatal(project)
			}
		}
		compareEqual(t, after.Execution, before.Execution)
		if path == "/api/project-board" {
			compareEqual(t, after.Counts, before.Counts)
			compareEqual(t, after.Tasks, before.Tasks)
			compareEqual(t, after.Goals, before.Goals)
		}
	}
}

func caseConsoleComparison(t *testing.T) {
	testHome(t)
	for _, contract := range []int{0, 1} {
		t.Run([]string{"before-engine", "activated"}[contract], func(t *testing.T) {
			a, _, b, sb, id, c, h := consoleExecutionFixture(t)
			setEndpointContract(t, b, contract)
			wakes := 0
			c.wakeEngine = func(project, _ string) {
				wakes++
				if project != b {
					t.Error("wrong wake", project)
				}
			}
			beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
			for _, action := range []string{"start", "stop"} {
				out := consolePost(h, "/run/goal?project="+id, `{"goal":"g","action":"`+action+`"}`)
				if out.Code != 409 || !strings.Contains(out.Body.String(), "/execution") || wakes != 0 || projectDBImage(t, b) != beforeB {
					t.Fatal(action, out.Code, out.Body, wakes)
				}
			}
			for _, action := range []string{"start", "stop"} {
				out := consolePost(h, "/run/goal?project="+id, `{"goal":"theora-compare-test","action":"`+action+`"}`)
				goal, err := sb.Goal(t.Context(), "theora-compare-test")
				if out.Code != 200 || err != nil || goal.Stopped != (action == "stop") {
					t.Fatal(action, out.Code, out.Body, goal, err)
				}
			}
			if wakes != 2 || projectDBImage(t, a) != beforeA {
				t.Fatal("comparison scope", wakes)
			}
		})
	}
	t.Run("CLI-contract-zero", func(t *testing.T) {
		b, sb := executionTestProject(t)
		seedTask(t, sb)
		setEndpointContract(t, b, 0)
		for _, action := range []string{"stop", "start"} {
			code, _, stderr := invoke(t, b, "goal", action, "g")
			goal, err := sb.Goal(t.Context(), "g")
			if code != 0 || stderr != "" || err != nil || goal.Stopped != (action == "stop") {
				t.Fatal(code, stderr, goal, err)
			}
		}
	})
}
