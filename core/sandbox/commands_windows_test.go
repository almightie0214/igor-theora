package sandbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

func checkCommands(t *testing.T, w *sandbox.Worker, work string, env sandbox.Env) {
	t.Run("child-env-git", func(t *testing.T) {
		r, err := w.Run(t.Context(), sandbox.Command{Line: `node -e "console.log(JSON.stringify(Object.fromEntries('USERPROFILE HOME APPDATA LOCALAPPDATA TEMP TMP GOCACHE GOMODCACHE GOTMPDIR NPM_CONFIG_CACHE PIP_CACHE_DIR CARGO_HOME'.split(' ').map(k=>[k,process.env[k]]))))"`})
		var vars map[string]string
		if err != nil || r.Exit != 0 || json.Unmarshal(r.Stdout, &vars) != nil {
			t.Fatalf("environment: %v, %s", err, r.Stderr)
		}
		for _, key := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "NPM_CONFIG_CACHE", "PIP_CACHE_DIR", "CARGO_HOME"} {
			root := env.State
			switch key {
			case "GOCACHE", "GOMODCACHE", "GOTMPDIR", "NPM_CONFIG_CACHE", "PIP_CACHE_DIR", "CARGO_HOME":
				root = env.Cache
			}
			rel, err := filepath.Rel(root, vars[key])
			if err != nil || !filepath.IsLocal(rel) {
				t.Fatalf("%s=%q outside %s", key, vars[key], root)
			}
		}
		r, err = w.Run(t.Context(), sandbox.Command{Line: `git init && echo test>tracked && git add tracked && git -c user.name=Fixture -c user.email=test@localhost commit -m fixture && git status --short -- tracked`})
		if err != nil || r.Exit != 0 {
			t.Fatalf("git: %v: %s %s", err, r.Stdout, r.Stderr)
		}
	})
	t.Run("stall", func(t *testing.T) {
		const stall = 800 * time.Millisecond
		start := time.Now()
		r, err := w.Run(t.Context(), sandbox.Command{Line: `node -e "const end=Date.now()+2100;while(Date.now()<end){}"`, Stall: stall})
		if err != nil || r.Exit != 0 || r.Stopped != "" || time.Since(start) <= stall {
			t.Fatalf("busy: %+v %v", r, err)
		}
		r, err = w.Run(t.Context(), sandbox.Command{Line: `node -e "console.log(process.pid);setTimeout(()=>{},60000)"`, Stall: stall, Timeout: 10 * time.Second})
		if err != nil || r.Stopped != "stalled" {
			t.Fatalf("idle: %+v %v", r, err)
		}
		checkGone(t, pidFrom(t, r.Stdout))
		checkAlive(t, w)
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan sandbox.Result, 1)
		go func() {
			r, err := w.Run(ctx, sandbox.Command{Line: `node -e "require('fs').writeFileSync('cancel.pid',String(process.pid));setTimeout(()=>{},60000)"`})
			if err != nil {
				r.Stopped = err.Error()
			}
			done <- r
		}()
		var data []byte
		until := time.Now().Add(10 * time.Second)
		for len(data) == 0 && time.Now().Before(until) {
			data, _ = os.ReadFile(filepath.Join(work, "cancel.pid"))
			time.Sleep(20 * time.Millisecond)
		}
		pid := pidFrom(t, data)
		other, otherPID := backgroundPID(t, w)
		checkAlive(t, w)
		cancel()
		select {
		case r := <-done:
			if r.Stopped != "canceled" {
				t.Fatalf("%+v", r)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("cancel timed out")
		}
		checkGone(t, pid)
		if _, done, err := w.Output(other); err != nil || done {
			t.Fatalf("unrelated job after cancel: done=%v err=%v", done, err)
		}
		if err := w.Stop(other); err != nil {
			t.Fatal(err)
		}
		checkGone(t, otherPID)
		checkAlive(t, w)
	})
	t.Run("background", func(t *testing.T) { checkBackground(t, w) })
}

func checkBackground(t *testing.T, w *sandbox.Worker) {

	id, pid := backgroundPID(t, w)
	r, done, err := w.Output(id)
	if err != nil || done || len(r.Stdout) != 0 {
		t.Fatalf("second read: %+v %v %v", r, done, err)
	}
	if err := w.Stop(id); err != nil {
		t.Fatal(err)
	}
	r, done, err = w.Status(id)
	if err != nil || !done || r.Stopped != "canceled" {
		t.Fatalf("status after stop: %+v %v %v", r, done, err)
	}
	r, done, err = w.Output(id)
	if err != nil || !done || r.Stopped != "canceled" {
		t.Fatalf("stopped: %+v %v %v", r, done, err)
	}
	checkGone(t, pid)
	checkFinishedBackground(t, w)
}

func checkFinishedBackground(t *testing.T, w *sandbox.Worker) {
	t.Helper()
	id, err := w.Background(sandbox.Command{Line: "echo finished & exit /b 7"})
	if err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		status, done, err := w.Status(id)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			r, done, err := w.Output(id)
			if err != nil || !done || r.Exit != 7 || strings.TrimSpace(string(status.Stdout)) != "finished" || string(status.Stdout) != string(r.Stdout) {
				t.Fatalf("status %+v output %+v done %t error %v", status, r, done, err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("background never exited")
}

func checkAlive(t *testing.T, w *sandbox.Worker) {
	t.Helper()
	r, err := w.Run(t.Context(), sandbox.Command{Line: "echo alive", Timeout: 2 * time.Second})
	if err != nil || r.Exit != 0 || strings.TrimSpace(string(r.Stdout)) != "alive" {
		t.Fatalf("%+v %v", r, err)
	}
}

func pidFrom(t *testing.T, b []byte) uint32 {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	if err != nil || n == 0 {
		t.Fatalf("expected child PID, got %q", b)
	}
	return uint32(n)
}

func backgroundPID(t *testing.T, w *sandbox.Worker) (uint64, uint32) {
	t.Helper()
	id, err := w.Background(sandbox.Command{Line: `node -e "console.log(process.pid);setTimeout(()=>{},60000)"`, Stall: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		r, done, err := w.Output(id)
		if err != nil || done {
			t.Fatalf("background: %+v %v", r, err)
		}
		if len(r.Stdout) > 0 {
			return id, pidFrom(t, r.Stdout)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("no background output")
	return 0, 0
}

func checkGone(t *testing.T, pid uint32) {
	t.Helper()
	// The host cannot open handles to the sandbox account's processes.
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		if err != nil {
			t.Fatal(err)
		}
		var entry windows.ProcessEntry32
		entry.Size = uint32(unsafe.Sizeof(entry))
		for err = windows.Process32First(snap, &entry); err == nil && entry.ProcessID != pid; err = windows.Process32Next(snap, &entry) {
		}
		windows.CloseHandle(snap)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("child %d still running", pid)
}
