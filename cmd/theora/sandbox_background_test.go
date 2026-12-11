package main_test

import (
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The job announces its output, then holds a connection open for its lifetime.
// This conversation starts one background job, which is exposed as job 1.
const previewJob = 1

func sandboxBackground(t *testing.T) (*sandboxChat, int) {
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
	c := sandboxConsole(t)
	testdir.Write(t, filepath.Join(c.repo, "preview.cjs"), fmt.Sprintf(`process.stdout.write("Preview ready\n", () => {
  require("node:http").get(%q + "?pid=" + process.pid);
});`, callback))
	c.sandboxOpen()
	c.sandboxSend(start, testdir.CallReply("shell", "command", command, "background", true, "host", true))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	got := c.sandboxResult(start)
	if line, _, _ := strings.Cut(got, "\n"); line != fmt.Sprintf("id=%d", previewJob) {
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
	c, _ := sandboxBackground(t)
	c.sandboxSend(question, testdir.CallReply("shell_output", "id", previewJob))
	if got := c.sandboxResult(question); !strings.Contains(got, "Preview ready") || !strings.Contains(got, "running") {
		t.Fatalf("preview output: %s", got)
	}
}

// Behavior 55: asking to stop a background job terminates the requested OS process.
func TestSRTSandboxStopBackground(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const question = "Stop the preview"
	c, pid := sandboxBackground(t)
	// The agent graph lists the job while it runs and after it stops.
	job := func() sandbox.Job {
		var g agentGraph
		c.get(c.path+"/agents", &g)
		if len(g.Background) != 1 || !strings.Contains(g.Background[0].Command, "preview.cjs") {
			t.Fatalf("background commands: %+v", g.Background)
		}
		return g.Background[0]
	}
	if j := job(); !j.EndedAt.IsZero() || j.StartedAt.IsZero() {
		t.Fatalf("running preview: %+v", j)
	}
	c.sandboxSend(question, testdir.CallReply("shell_stop", "id", previewJob))
	if got := c.sandboxResult(question); strings.Contains(got, "error:") {
		t.Fatal(got)
	}
	if j := job(); j.EndedAt.IsZero() || j.Stopped == "" {
		t.Fatalf("stopped preview: %+v", j)
	}
	const check = `try { process.kill(Number(process.argv[1]), 0); process.exitCode = 1 }
catch (e) { if (e.code !== "ESRCH") throw e }`
	if out, err := exec.CommandContext(t.Context(), "node", "-e", check, strconv.Itoa(pid)).CombinedOutput(); err != nil {
		t.Fatalf("preview process %d still present or inaccessible: %v %s", pid, err, out)
	}
}
