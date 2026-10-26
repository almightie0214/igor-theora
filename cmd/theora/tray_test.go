package main

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
)

func TestTrayMenu(t *testing.T) {
	t.Run("model", trayModelCases)
	t.Run("actions", trayActionCases)
	t.Run("changed-state", trayChangedCases)
	t.Run("closed", trayClosedCases)
	t.Run("work-join", trayWorkJoin)
	t.Run("serve-exit", trayServeExit)
	t.Run("serve-join", trayServeJoin)
	t.Run("serve-error", trayServeError)
}

func trayModelCases(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		state, label, tip, path string
		failure                 bool
	}{
		{"running", "엔진 끄기", "Theora · 엔진 켜짐", "/engine/stop", false},
		{"stopped", "엔진 켜기", "Theora · 엔진 꺼짐", "/engine/start", false},
		{"running", "엔진 켜기", "Theora · 엔진 관측 오류", "", true},
		{"", "엔진 켜기", "Theora · 엔진 관측 오류", "", false},
	} {
		ctx := contractContext(t)
		c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals(ctx))
		c.engineState = func(context.Context, string) (consoleRow, error) {
			if tc.failure {
				return nil, errors.New("observation failed")
			}
			return consoleRow{"state": tc.state}, nil
		}
		m := c.trayMenu()
		if m.labels != [3]string{"콘솔 열기", tc.label, "종료"} || m.tooltip != tc.tip || m.enginePath != tc.path || m.engineEnabled != (tc.path != "") {
			t.Fatalf("%+v: %+v", tc, m)
		}
	}
}

func trayActionCases(t *testing.T) {
	for _, tc := range []struct {
		name, state             string
		item                    int
		open, start, stop, exit bool
	}{
		{"open", "stopped", 0, true, false, false, false},
		{"start", "stopped", 1, false, true, false, false},
		{"stop", "running", 1, false, false, true, false},
		{"exit-on", "running", 2, false, false, true, true},
		{"exit-off", "stopped", 2, false, false, false, true},
		{"observation-error", "", 1, false, false, false, false},
		{"stop-error", "running", 2, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			_, _, c, _ := writeConsole(t)
			c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{"state": tc.state}, nil }
			opened, started, stopped := false, false, false
			c.openApp = func() error { opened = true; return nil }
			release := make(chan struct{})
			defer func() {
				close(release)
				if c.execution != nil {
					awaitSignal(t, c.execution.done)
				}
			}()
			c.support = func(context.Context, string) (executionSupport, error) {
				return executionSupport{Parent: 1, Child: 1}, nil
			}
			c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
				started = true
				root, err := engineRoot()
				if err != nil || binary != c.binary || !reflect.DeepEqual(args, []string{"run"}) || project != root || log != "run.log" {
					t.Error(binary, args, project, log, err)
				}
				readyConsoleExecution(t, c.home)
				return os.Getpid(), func() error { <-release; return nil }, nil
			}
			c.wakeEngine = func(project, address string) {
				stopped = true
				root, err := engineRoot()
				if err != nil || project != root || address != "" || len(c.exit) != 0 {
					t.Error("stop must precede UI exit", project, address, err)
				}
				if _, err := os.Stat(runtimePath(root, "stop")); err != nil {
					t.Error("missing shared engine stop action", err)
				}
			}
			if tc.name == "stop-error" {
				root, err := engineRoot()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(runtimePath(root, "stop"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			c.traySelect(tc.item, c.trayMenu().enginePath)
			if opened != tc.open || started != tc.start || stopped != tc.stop || (len(c.exit) == 1) != tc.exit {
				t.Fatal("effects", opened, started, stopped, len(c.exit), tc)
			}
		})
	}
}

func trayChangedCases(t *testing.T) {
	for _, tc := range []struct {
		shown, latest, label string
	}{
		{"running", "stopped", "엔진 끄기"},
		{"stopped", "running", "엔진 켜기"},
	} {
		t.Run(tc.shown+"-to-"+tc.latest, func(t *testing.T) {
			testHome(t)
			_, _, c, _ := writeConsole(t)
			state := tc.shown
			c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{"state": state}, nil }
			menu := c.trayMenu()
			if menu.labels[1] != tc.label || !menu.engineEnabled {
				t.Fatal("unexpected displayed command", menu)
			}
			state = tc.latest
			if state == "running" {
				readyConsoleExecution(t, c.home)
			}
			c.support = func(context.Context, string) (executionSupport, error) {
				return executionSupport{Parent: 1, Child: 1}, nil
			}
			c.start = func(string, []string, string, string) (int, func() error, error) {
				t.Error("displayed stop was replaced by engine start")
				return 0, nil, errors.New("unexpected start")
			}
			c.wakeEngine = func(string, string) { t.Error("displayed start was replaced by engine stop") }
			c.traySelect(1, menu.enginePath)
			root, err := engineRoot()
			if err != nil {
				t.Fatal(err)
			}
			assertFileAbsent(t, runtimePath(root, "stop"))
			if len(c.exit) != 0 {
				t.Fatal("engine selection requested UI exit")
			}
		})
	}
}

func trayClosedCases(t *testing.T) {
	testHome(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(contractContext(t))
		c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals(ctx))
		c.engineState = func(context.Context, string) (consoleRow, error) { t.Error("observed after closing"); return nil, nil }
		c.openApp = func() error { t.Error("opened after closing"); return nil }
		if canceled {
			cancel()
		} else {
			c.closing = true
		}
		for item := 0; item < 3; item++ {
			c.traySelect(item, "/engine/start")
		}
		if len(c.exit) != 0 {
			t.Fatal("exit after closing")
		}
		cancel()
	}
}

func trayWorkJoin(t *testing.T) {
	testHome(t)
	for _, loopFirst := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals(ctx))
			entered, release := make(chan struct{}), make(chan struct{})
			loop, joined := make(chan error, 1), make(chan error, 1)
			failure := errors.New("loop cleanup failed")
			c.openApp = func() error { close(entered); <-release; return nil }
			go c.traySelect(0, "")
			<-entered
			cancel()
			go func() { joined <- c.joinUI(loop) }()
			if loopFirst {
				loop <- failure
				close(loop)
			} else {
				close(release)
				loop <- failure
			}
			synctest.Wait()
			select {
			case <-joined:
				t.Fatal("UI join did not wait for both menu work and tray loop")
			default:
			}
			if loopFirst {
				close(release)
			} else {
				close(loop)
			}
			synctest.Wait()
			select {
			case err := <-joined:
				if !errors.Is(err, failure) {
					t.Fatal("lost loop cleanup error", err)
				}
			default:
				t.Fatal("UI join did not finish")
			}
		})
	}
}

func trayServeExit(t *testing.T) {
	for _, running := range []bool{false, true} {
		t.Run(map[bool]string{false: "off", true: "on"}[running], func(t *testing.T) {
			testHome(t)
			stopped := false
			choices := make(chan func(int, string), 1)
			f := newUIShutdown(t, func(f *uiShutdownTest) {
				f.c.tray = func(menu func() trayMenu, choose func(int, string)) (func() error, <-chan error, error) {
					choices <- choose
					return trayNoop(menu, choose)
				}
				observe := f.c.engineState
				f.c.engineState = func(ctx context.Context, project string) (consoleRow, error) {
					row, err := observe(ctx, project)
					if running {
						row["state"] = "running"
					}
					return row, err
				}
				f.c.wakeEngine = func(string, string) { stopped = true }
			})
			choose := <-choices
			choose(2, "")
			f.finish(t, nil, false)
			if stopped != running {
				t.Fatal("engine stop", stopped, running)
			}
		})
	}
}

func trayNoop(func() trayMenu, func(int, string)) (func() error, <-chan error, error) {
	return func() error { return nil }, nil, nil
}

func trayServeJoin(t *testing.T) {
	testHome(t)
	workEntered, workEnded := make(chan struct{}), make(chan struct{})
	workRelease, loopRelease, loopEnded := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var workOnce, loopOnce sync.Once
	releaseWork := func() { workOnce.Do(func() { close(workRelease) }) }
	releaseLoop := func() { loopOnce.Do(func() { close(loopRelease) }) }
	defer releaseWork()
	defer releaseLoop()
	stop := make(chan struct{})
	choices := make(chan func(int, string), 1)
	f := newUIShutdown(t, func(f *uiShutdownTest) {
		f.workEnded = workEnded
		f.c.openApp = func() error {
			close(workEntered)
			<-workRelease
			close(workEnded)
			return nil
		}
		f.c.tray = func(_ func() trayMenu, choose func(int, string)) (func() error, <-chan error, error) {
			choices <- choose
			done := make(chan error, 1)
			go func() {
				<-loopRelease
				close(loopEnded)
				done <- nil
				close(done)
			}()
			return func() error {
				f.c.mu.Lock()
				closing := f.c.closing
				f.c.mu.Unlock()
				if !closing {
					t.Error("tray stopped before closing admission")
				}
				choose(0, "")
				close(stop)
				return nil
			}, done, nil
		}
		originalStart := f.c.start
		f.c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
			select {
			case <-loopEnded:
			default:
				t.Error("new UI before tray ended")
			}
			return originalStart(binary, args, project, log)
		}
	})
	choose := <-choices
	go choose(0, "")
	awaitSignal(t, workEntered)
	f.post(t, "/ui/restart", "{}")
	awaitSignal(t, stop)
	releaseLoop()
	releaseWork()
	f.finish(t, nil, true)
}

func trayServeError(t *testing.T) {
	for _, startup := range []bool{true, false} {
		t.Run(map[bool]string{true: "startup", false: "loop"}[startup], func(t *testing.T) {
			testHome(t)
			project, s := projectStore(t)
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			c := newConsoleControl(ctx, project, "", newConsoleSignals(ctx))
			failure := errors.New("tray failure")
			started := make(chan struct{})
			c.tray = func(func() trayMenu, func(int, string)) (func() error, <-chan error, error) {
				close(started)
				if startup {
					return nil, nil, failure
				}
				done := make(chan error, 1)
				return func() error { done <- failure; close(done); return nil }, done, nil
			}
			done := make(chan error, 1)
			go func() { done <- c.serveConsole(ctx, cancel, s, "127.0.0.1:0", "") }()
			awaitSignal(t, started)
			if !startup {
				c.exit <- ""
			}
			select {
			case err := <-done:
				if !errors.Is(err, failure) {
					t.Fatal("tray failure lost", err)
				}
			case <-contractContext(t).Done():
				t.Fatal("UI did not return tray failure")
			}
			assertFileAbsent(t, runtimePath(project, "ui.pid"))
		})
	}
}
