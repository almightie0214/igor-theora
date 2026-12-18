package taskloop_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 51: a Task cannot read a protected project file and reports the reason if isolation cannot be verified at startup.
// Git in the sandbox sees a project file whose path is longer in the Task's folder than Windows allows by default,
// and Node can list every ancestor of the Task's folder.
func TestSRTSandboxTaskProtection(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	folder := filepath.Join(f.task.Repo, "private.local")
	secret := filepath.Join(folder, "note.txt")
	testdir.Write(t, secret, "private example")
	f.task.DenyRead = []string{folder}
	long := longName(f.task.Repo)
	testdir.Write(t, filepath.Join(f.task.Repo, filepath.FromSlash(long)), "long base\n")
	f.git("add", long)
	f.git("commit", "-m", "long base", "--", long)
	read := call("read", "path", secret)
	status := call("shell", "command", "git rev-parse --show-toplevel && git add -A && git status --porcelain")
	// Build tools such as esbuild open every ancestor of the folder they resolve from with generic read and list it.
	ancestors := call("shell", "command", `node -e "const fs=require('fs'),p=require('path');let d=process.cwd();for(;;){fs.closeSync(fs.openSync(d,'r'));fs.readdirSync(d);const u=p.dirname(d);if(u===d)break;d=u}console.log('listed ancestors')"`)
	f.impl = testdir.Steps(testdir.Fixed(respond(read, write(long, "long change\n"), status, ancestors)),
		testdir.Check(respond(write("document.txt", "Protected read refused."), done()), func(q codex.Request) {
			got := testdir.ToolOutput(q, read.CallID)
			if !strings.HasPrefix(got, "error:") || !strings.Contains(got, "note.txt") || strings.Contains(got, "private example") {
				t.Errorf("protected read: %q", got)
			}
			if got := testdir.ToolOutput(q, ancestors.CallID); !strings.Contains(got, "listed ancestors") {
				t.Errorf("listing the Task folder's ancestors: %s", got)
			}
			checkLongStatus(t, testdir.ToolOutput(q, status.CallID), long)
		}),
	)
	f.finish()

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

// checkLongStatus expects Git in the Task folder to stage the long file, after
// confirming that its path there passes the 259-character limit.
func checkLongStatus(t *testing.T, out, long string) {
	t.Helper()
	_, rest, _ := strings.Cut(out, "stdout:\n")
	root, status, _ := strings.Cut(rest, "\n")
	if len(root)+1+len(long) <= 259 || !strings.Contains(status, "M  "+long) {
		t.Errorf("Git status of a long path in the Task folder (%d characters): %s", len(root)+1+len(long), out)
	}
}

// Behavior 53: a command continues while I/O advances and reports a stall when both output and I/O stop.
// Run serially in this binary on Windows to keep permission cleanup within the 1.5 s stall limit.
func TestSandboxCommandProgress(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Parallel()
	}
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
	// On Windows this increases OtherOperationCount without transferring bytes.
	probe := call("shell", "command", `node -e "const fs=require('node:fs'),end=Date.now()+4000;while(Date.now()<end)fs.existsSync('missing-progress-probe.txt')"`, "timeout_seconds", 15)
	f.impl = testdir.Steps(testdir.Fixed(respond(active, idle, probe)),
		testdir.Check(respond(write("document.txt", "Progress checked."), done()), func(q codex.Request) {
			if got := testdir.ToolOutput(q, probe.CallID); !strings.Contains(got, "stopped=stalled") {
				t.Errorf("metadata loop should stall: %s", got)
			}
			running := testdir.ToolOutput(q, active.CallID)
			stopped := testdir.ToolOutput(q, idle.CallID)
			if !strings.Contains(running, "Finished reading") || !strings.Contains(running, "exit_code=0") || !strings.Contains(stopped, "stopped=stalled") {
				t.Errorf("command results: active %s, idle %s", running, stopped)
			}
		}),
	)
	f.finish()
}
