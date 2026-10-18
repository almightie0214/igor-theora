package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleEngineMenuJS(t *testing.T) {
	dir := consoleModuleDir(t, "console_engine_menu_test.mjs", "console_project_route_test.mjs")
	path := filepath.Join(dir, "console_engine_menu_test.mjs")
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(script), "run('refreshOnce()')", "run('screenBase({sources:[{project:currentProject(),snapshot:menuData}]})')")
	text = strings.Replace(text, "return {ok:true,status:200,text:async()=>'{}'};", "screenRows({...menuData,project:currentProject()});return {ok:true,status:200,text:async()=>'{}'};", 1)
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "console_engine_menu_test.mjs")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}

func TestConsoleEngineMenuStart(t *testing.T) {
	for _, mode := range []string{"cold", "concurrent", "alive", "failed"} {
		t.Run(mode, func(t *testing.T) { consoleMenuStart(t, mode) })
	}
}

func consoleMenuStart(t *testing.T, mode string) {
	dir, s, c, h := writeConsole(t)
	if _, err := s.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, dir, 1)
	if _, err := s.SetExecutionAutoStart(context.Background(), true, 0); err != nil {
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
		// Exercise the real cold-parent reset, including its file lock. Taking
		// that lock in engine/start would prevent this initialization.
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
	consoleMenuRequest(t, h, mode)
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
	if mode == "cold" || mode == "concurrent" {
		if control.AutoStart || control.Generation != 2 {
			t.Fatal("cold start did not reset execution", control)
		}
		selectedConsoleExecution(t, s)
	}
	t.Logf("%s: launches=%d; contract=%d generation=%d auto=%t", mode, calls, control.Contract, control.Generation, control.AutoStart)
}

func consoleMenuRequest(t *testing.T, h http.Handler, mode string) {
	if mode == "concurrent" {
		results := make(chan *httptest.ResponseRecorder, 2)
		for i := 0; i < 2; i++ {
			go func() { results <- consolePost(h, "/engine/start", `{}`) }()
		}
		a, b := <-results, <-results
		if !((a.Code == 200 && b.Code == 409) || (a.Code == 409 && b.Code == 200)) {
			t.Fatal(a.Code, a.Body, b.Code, b.Body)
		}
		return
	}
	out := consolePost(h, "/engine/start", `{}`)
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

func TestConsoleEngineMenuRestart(t *testing.T) {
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

func TestConsoleEngineMenuSnapshot(t *testing.T) {
	_, _, _, h := writeConsole(t)
	out := projectRequest(h, "GET", "/api/snapshot", "", "")
	var data struct{ Engine map[string]any }
	if err := json.Unmarshal(out.Body.Bytes(), &data); err != nil || out.Code != 200 {
		t.Fatal(out.Code, out.Body, err)
	}
	if data.Engine["ui_pid"] != float64(os.Getpid()) {
		t.Fatal(fmt.Sprint(data.Engine))
	}
}
