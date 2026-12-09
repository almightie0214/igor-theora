package main_test

import (
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The job announces its output, then holds a connection open for its lifetime.
func sandboxBackground(t *testing.T, question, tool string) (*sandboxChat, int) {
	t.Helper()
	ready := make(chan string, 1)
	callback := testdir.Server(t, func(_ http.ResponseWriter, r *http.Request) {
		ready <- r.URL.Query().Get("pid")
		select {
		case <-r.Context().Done():
		case <-t.Context().Done():
		}
	})
	const start = "Start the preview"
	command := "node preview.cjs"
	if runtime.GOOS == "linux" {
		// Let the worker reap the preview process directly when its job stops.
		command = "exec " + command
	}
	actions := map[string]func(codex.Request) codex.Item{
		start: sandboxCall("shell", "command", command, "background", true, "host", true),
	}
	actions[question] = func(q codex.Request) codex.Item {
		for _, item := range slices.Backward(q.Items) {
			var id uint64
			if item.Kind == "function_call_output" {
				if _, err := fmt.Sscanf(item.Output, "id=%d", &id); err == nil {
					return testdir.Call(tool, "id", id)
				}
			}
		}
		return codex.Item{Kind: "message", Role: "assistant", Text: "Missing preview job ID"}
	}
	c := sandboxConsole(t, actions)
	testdir.Write(t, filepath.Join(c.repo, "preview.cjs"), fmt.Sprintf(`process.stdout.write("Preview ready\n", () => {
  require("node:http").get(%q + "?pid=" + process.pid);
});`, callback))
	c.sandboxOpen()
	c.sendMessage(c.path, start)
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	if got := c.sandboxReply(start); !strings.HasPrefix(got, "id=") {
		t.Fatalf("starting preview: %s", got)
	}
	rawPID := receive(t, ready, c.eventsCh, "preview startup")
	pid, err := strconv.Atoi(rawPID)
	if err != nil || pid <= 0 {
		t.Fatalf("invalid preview PID %q", rawPID)
	}
	return c, pid
}

// Behavior 54: asking for a running background job's progress returns its output.
func TestSRTSandboxBackgroundOutput(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const question = "Show preview progress"
	c, _ := sandboxBackground(t, question, "shell_output")
	c.sendMessage(c.path, question)
	if got := c.sandboxReply(question); !strings.Contains(got, "Preview ready") || !strings.Contains(got, "running") {
		t.Fatalf("preview output: %s", got)
	}
}

// Behavior 55: asking to stop a background job terminates the requested OS process.
func TestSRTSandboxStopBackground(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const question = "Stop the preview"
	c, pid := sandboxBackground(t, question, "shell_stop")
	c.sendMessage(c.path, question)
	if got := c.sandboxReply(question); strings.Contains(got, "error:") {
		t.Fatal(got)
	}
	const check = `try { process.kill(Number(process.argv[1]), 0); process.exitCode = 1 }
catch (e) { if (e.code !== "ESRCH") throw e }`
	if out, err := exec.CommandContext(t.Context(), "node", "-e", check, strconv.Itoa(pid)).CombinedOutput(); err != nil {
		t.Fatalf("preview process %d still present or inaccessible: %v %s", pid, err, out)
	}
}
