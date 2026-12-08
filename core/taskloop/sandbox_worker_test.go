package taskloop_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The implementer copies the tool's answer into the document the Task delivers.
func sandboxDeliver(request codex.Item) testdir.Answer {
	return func(_ *http.Request, q codex.Request) (codex.Response, error) {
		for _, item := range q.Items {
			if item.Kind == "function_call_output" && item.CallID == request.CallID {
				return respond(write("document.txt", item.Output), done()), nil
			}
		}
		return respond(request), nil
	}
}

// Behavior 51: a Task cannot read a protected project file and reports the reason if isolation cannot be verified at startup.
func TestSRTSandboxTaskProtection(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	folder := filepath.Join(f.task.Repo, "private.local")
	secret := filepath.Join(folder, "note.txt")
	testdir.Write(t, secret, "private example")
	f.task.DenyRead = []string{folder}
	f.impl = sandboxDeliver(call("read", "path", secret))
	f.finish()
	got := f.file("document.txt")
	if !strings.HasPrefix(got, "error:") || !strings.Contains(got, "note.txt") || strings.Contains(got, "private example") {
		t.Fatalf("protected read: %q", got)
	}

	bad := newTask(t)
	bad.opts.StartWorker = nil
	bad.register()
	protected := filepath.Join(bad.opts.Home, "projects")
	if err := os.Remove(protected); err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, protected, "a file occupies the required protected directory")
	err := bad.run()
	if err == nil || !strings.Contains(err.Error(), protected) || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("unverifiable protection: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bad.task.Repo, "document.txt")); !os.IsNotExist(err) {
		t.Fatalf("Task delivered work despite startup failure: %v", err)
	}
}

// Behavior 53: a command continues while I/O advances and reports a stall when both output and I/O stop.
func TestSandboxCommandProgress(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	testdir.Write(t, filepath.Join(f.opts.Home, "config", "theora.json"), strings.Replace(settings, `"no_progress_minutes":3`, `"no_progress_minutes":0.025`, 1))
	testdir.Write(t, filepath.Join(f.task.Repo, "progress.cjs"), `const fs = require("node:fs");
const end = Date.now() + 3500;
while (Date.now() < end) fs.readFileSync("base.txt");
console.log("Finished reading");`)
	f.git("add", "progress.cjs")
	f.git("commit", "-m", "Add a reader")
	active := call("shell", "command", "node progress.cjs")
	idle := call("shell", "command", `node -e "setInterval(() => {}, 60000)"`, "timeout_seconds", 15)
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		var output []string
		for _, item := range q.Items {
			if item.Kind == "function_call_output" && (item.CallID == active.CallID || item.CallID == idle.CallID) {
				output = append(output, item.Output)
			}
		}
		if len(output) == 0 {
			return respond(active, idle), nil
		}
		return respond(write("document.txt", strings.Join(output, "\n")), done()), nil
	}
	f.finish()
	got := f.file("document.txt")
	if !strings.Contains(got, "Finished reading") || !strings.Contains(got, "exit_code=0") || !strings.Contains(got, "stopped=stalled") {
		t.Errorf("command results: %s", got)
	}
}
