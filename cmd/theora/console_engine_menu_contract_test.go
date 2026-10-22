package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleEngineMenuJS(t *testing.T) {
	dir := consoleModuleDir(t, "console_engine_menu_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_engine_menu_test.mjs")
}

func caseConsoleEngineMenuRestart(t *testing.T) {
	for _, mode := range []string{"missing", "invalid", "next", "self-error"} {
		t.Run(mode, func(t *testing.T) {
			dir, _, c, h := writeConsole(t)
			c.executable = func() (string, error) {
				if mode == "self-error" {
					return "", errors.New("self executable error")
				}
				return "self.exe", nil
			}
			want := "self.exe"
			if mode == "invalid" {
				writeTestFile(t, runtimePath(dir, "next"), filepath.Join(dir, "outside.exe"))
			}
			if mode == "next" {
				want = runtimePath(dir, "next.exe")
				writeTestFile(t, want, "binary")
				writeTestFile(t, runtimePath(dir, "next"), want)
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
	for _, mode := range []string{"cold", "fresh", "concurrent", "alive", "failed"} {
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
	a, _, dir, s, id, c, h := consoleExecutionFixture(t)
	beforeA := projectDBImage(t, a)
	if mode == "fresh" {
		projectionSQL(t, dir, "DELETE FROM run_control")
	} else if _, err := s.SetExecutionAutoStart(context.Background(), true, 0); err != nil {
		t.Fatal(err)
	}
	calls := 0
	wait := make(chan struct{})
	defer close(wait)
	c.executable = func() (string, error) { return "fixture.exe", nil }
	c.support = func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}
	c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
		calls++
		if binary != "fixture.exe" || !reflect.DeepEqual(args, []string{"run"}) || project != dir || log != "run.log" {
			t.Error(binary, args, project, log)
		}
		if mode == "failed" {
			return 0, nil, errors.New("injected launch failure")
		}

		opts := parentTestOptions(binary, io.Discard, io.Discard)
		if code, err := writeParentControl(context.Background(), dir, []string{"run", "--child"}, opts); code != 0 || err != nil {
			t.Error(code, err)
		}
		readyConsoleExecution(t, dir)
		return os.Getpid(), func() error { <-wait; return nil }, nil
	}
	if mode == "alive" {
		readyConsoleExecution(t, dir)
	}
	consoleMenuRequest(t, h, "/engine/start?project="+id, mode)
	if projectDBImage(t, a) != beforeA {
		t.Fatal("engine start changed console project")
	}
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
	}
	t.Logf("%s: launches=%d; contract=%d generation=%d auto=%t", mode, calls, control.Contract, control.Generation, control.AutoStart)
}

func caseConsoleEngineSignals(t *testing.T) {
	a, _, b, _, id, c, h := consoleExecutionFixture(t)
	readyConsoleExecution(t, b)
	woke := ""
	c.wakeEngine = func(project, address string) {
		woke = project
		if address != "" {
			t.Error(address)
		}
	}
	for _, name := range []string{"stop", "reload"} {
		out := consolePost(h, "/engine/"+name+"?project="+id, "{}")
		if out.Code != 200 || woke != b {
			t.Fatal(out.Code, out.Body, woke)
		}
		if _, err := os.Stat(runtimePath(b, name)); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(runtimePath(a, name)); !os.IsNotExist(err) {
			t.Fatal("signal escaped target", err)
		}
	}
	if consoleWritePath("/run/control") || uiKnownPath("/run/control") || consoleTargetPath("/run/control") {
		t.Fatal("removed control is registered")
	}
	out := consolePost(h, "/run/control?project="+id, "{}")
	if out.Code != 405 {
		t.Fatal(out.Code, out.Body)
	}
}

func caseConsoleEngineObservation(t *testing.T) {
	a, sa, b, _, id, _, _ := consoleExecutionFixture(t)
	var before, after consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &before)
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
